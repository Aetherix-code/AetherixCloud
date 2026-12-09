package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// mcpCmd is `ax mcp`: a stdio MCP server that proxies to the cluster's
// remote /mcp endpoint using the CLI's credentials. It lets stdio-only hosts
// (Cursor, Claude Desktop, Codex) drive the cluster with no OAuth setup.
func mcpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run an MCP server on stdio that proxies to the cluster (for Cursor, Claude Desktop, Codex)",
		Long: `Runs a Model Context Protocol server on stdin/stdout. Every tool, resource and
prompt is forwarded to the cluster's /mcp endpoint using the credentials of the
current ax context (API token). Scope and RBAC limits of that token apply.

Add it to your agent, e.g. in Cursor's mcp.json:

  { "mcpServers": { "aetherix": { "command": "ax", "args": ["mcp"] } } }

See "ax mcp config" for ready-made snippets.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := resolveContext()
			if err != nil {
				return err
			}
			hc, err := c.httpClient()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			srv, cs, err := newMCPProxy(ctx, mcpEndpoint(c), withBearer(hc, c.Token))
			if err != nil {
				return err
			}
			defer cs.Close()
			go func() { _ = cs.Wait(); stop() }() // remote went away => exit
			return srv.Run(ctx, &sdk.StdioTransport{})
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "config [cursor|claude|vscode]",
		Short: "Print an MCP configuration snippet for an agent",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := resolveContext()
			if err != nil {
				return err
			}
			kind := "cursor"
			if len(args) == 1 {
				kind = args[0]
			}
			entry := map[string]any{"command": "ax", "args": []string{"mcp"}}
			if gf.context != "" {
				entry["args"] = []string{"--context", gf.context, "mcp"}
			}
			var doc any
			switch kind {
			case "cursor", "claude":
				doc = map[string]any{"mcpServers": map[string]any{"aetherix": entry}}
			case "vscode":
				entry["type"] = "stdio"
				doc = map[string]any{"servers": map[string]any{"aetherix": entry}}
			default:
				return fmt.Errorf("unknown agent %q (cursor, claude, vscode)", kind)
			}
			b, _ := json.MarshalIndent(doc, "", "  ")
			fmt.Fprintln(cmd.OutOrStdout(), string(b))
			fmt.Fprintf(cmd.ErrOrStderr(), "\nRemote connector URL (OAuth, for ChatGPT/Claude): %s\n", mcpEndpoint(c))
			return nil
		},
	})
	return cmd
}

func mcpEndpoint(c *Context) string { return strings.TrimRight(c.URL, "/") + "/mcp" }

type bearerTransport struct {
	next  http.RoundTripper
	token string
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	r.Header.Set("User-Agent", "ax-mcp/"+version)
	return b.next.RoundTrip(r)
}

func withBearer(hc *http.Client, token string) *http.Client {
	next := hc.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	cp := *hc
	cp.Transport = bearerTransport{next: next, token: token}
	return &cp
}

// newMCPProxy connects to the remote MCP endpoint and returns a local server
// that mirrors its tools, resources, resource templates and prompts and
// forwards every call.
func newMCPProxy(ctx context.Context, endpoint string, hc *http.Client) (*sdk.Server, *sdk.ClientSession, error) {
	cl := sdk.NewClient(&sdk.Implementation{Name: "ax-mcp", Title: "ax mcp", Version: version}, nil)
	cs, err := cl.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to %s: %w", endpoint, err)
	}
	init := cs.InitializeResult()
	impl := &sdk.Implementation{Name: "aetherixcloud", Version: version}
	opts := &sdk.ServerOptions{}
	if init != nil {
		if init.ServerInfo != nil {
			impl = init.ServerInfo
		}
		opts.Instructions = init.Instructions
	}
	srv := sdk.NewServer(impl, opts)
	caps := (*sdk.ServerCapabilities)(nil)
	if init != nil {
		caps = init.Capabilities
	}

	if caps == nil || caps.Tools != nil {
		for t, err := range cs.Tools(ctx, nil) {
			if err != nil {
				cs.Close()
				return nil, nil, fmt.Errorf("list tools: %w", err)
			}
			name := t.Name
			srv.AddTool(t, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				var args any
				if len(req.Params.Arguments) > 0 {
					if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
						return nil, err
					}
				}
				return cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
			})
		}
	}
	readThrough := func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: req.Params.URI})
	}
	if caps == nil || caps.Resources != nil {
		for r, err := range cs.Resources(ctx, nil) {
			if err != nil {
				break // resources are optional for the proxy
			}
			srv.AddResource(r, readThrough)
		}
		for r, err := range cs.ResourceTemplates(ctx, nil) {
			if err != nil {
				break
			}
			srv.AddResourceTemplate(r, readThrough)
		}
	}
	if caps == nil || caps.Prompts != nil {
		for p, err := range cs.Prompts(ctx, nil) {
			if err != nil {
				break
			}
			name := p.Name
			srv.AddPrompt(p, func(ctx context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				return cs.GetPrompt(ctx, &sdk.GetPromptParams{Name: name, Arguments: req.Params.Arguments})
			})
		}
	}
	return srv, cs, nil
}

var _ = errors.New

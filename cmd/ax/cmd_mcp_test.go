package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestMCPProxyMirrorsRemote(t *testing.T) {
	remote := sdk.NewServer(&sdk.Implementation{Name: "remote", Version: "1"}, &sdk.ServerOptions{Instructions: "be careful"})
	type in struct {
		Name string `json:"name"`
	}
	sdk.AddTool(remote, &sdk.Tool{Name: "hello", Description: "greets", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, req *sdk.CallToolRequest, a in) (*sdk.CallToolResult, any, error) {
			return nil, map[string]any{"greeting": "hi " + a.Name}, nil
		})
	remote.AddResource(&sdk.Resource{URI: "aetherix://x", Name: "x", MIMEType: "text/plain"},
		func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: req.Params.URI, Text: "resource-body"}}}, nil
		})
	remote.AddPrompt(&sdk.Prompt{Name: "p"}, func(ctx context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{{Role: "user", Content: &sdk.TextContent{Text: "prompt-body"}}}}, nil
	})
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return remote }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	var gotAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()

	ctx := context.Background()
	srv, rcs, err := newMCPProxy(ctx, ts.URL, withBearer(http.DefaultClient, "axt_secrettoken"))
	require.NoError(t, err)
	defer rcs.Close()
	require.Equal(t, "Bearer axt_secrettoken", gotAuth)

	// a local client talks to the proxy over an in-memory transport (stands in for stdio)
	ct, st := sdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	require.NoError(t, err)
	defer ss.Close()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "host", Version: "1"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	defer cs.Close()

	require.Equal(t, "be careful", cs.InitializeResult().Instructions)
	tools, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, tools.Tools, 1)
	require.True(t, tools.Tools[0].Annotations.ReadOnlyHint)
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "hello", Arguments: map[string]any{"name": "ax"}})
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.Equal(t, map[string]any{"greeting": "hi ax"}, res.StructuredContent)
	rr, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "aetherix://x"})
	require.NoError(t, err)
	require.Equal(t, "resource-body", rr.Contents[0].Text)
	gp, err := cs.GetPrompt(ctx, &sdk.GetPromptParams{Name: "p"})
	require.NoError(t, err)
	require.Equal(t, "prompt-body", gp.Messages[0].Content.(*sdk.TextContent).Text)
}

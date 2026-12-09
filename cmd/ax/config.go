package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"context"
	"github.com/aetherix/aetherixcloud/gen/aetherix/v1/aetherixv1connect"
	"github.com/aetherix/aetherixcloud/internal/api"
)

// Context is one cluster connection.
type Context struct {
	URL      string `json:"url"`
	Token    string `json:"token"`
	CAPEM    string `json:"ca_pem,omitempty"`
	Insecure bool   `json:"insecure,omitempty"`
	// ServerName overrides TLS verification name (dev clusters via 127.0.0.1).
	ServerName string `json:"server_name,omitempty"`
}

// Config is ~/.config/aetherix/config.json.
type Config struct {
	Current  string              `json:"current"`
	Contexts map[string]*Context `json:"contexts"`
}

func configPath() string {
	if p := os.Getenv("AX_CONFIG"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "aetherix", "config.json")
}

func loadConfig() (*Config, error) {
	c := &Config{Contexts: map[string]*Context{}}
	b, err := os.ReadFile(configPath())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if c.Contexts == nil {
		c.Contexts = map[string]*Context{}
	}
	return c, nil
}

func (c *Config) save() error {
	if err := os.MkdirAll(filepath.Dir(configPath()), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(configPath(), b, 0o600)
}

// resolveContext applies --context, AX_URL/AX_TOKEN and the current context.
func resolveContext() (*Context, error) {
	if u := os.Getenv("AX_URL"); u != "" {
		return &Context{URL: u, Token: os.Getenv("AX_TOKEN"), Insecure: os.Getenv("AX_INSECURE") != ""}, nil
	}
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	name := gf.context
	if name == "" {
		name = cfg.Current
	}
	if name == "" {
		return nil, errors.New("no cluster configured: run `ax machine init`, `ax dev up` or `ax context add`")
	}
	ctx, ok := cfg.Contexts[name]
	if !ok {
		return nil, fmt.Errorf("unknown context %q", name)
	}
	return ctx, nil
}

func (c *Context) httpClient() (*http.Client, error) {
	if strings.HasPrefix(c.URL, "http://") {
		return api.H2CClient(), nil
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: c.ServerName}
	switch {
	case c.CAPEM != "":
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(c.CAPEM)) {
			return nil, errors.New("invalid CA in context")
		}
		tc.RootCAs = pool
	case c.Insecure:
		tc.InsecureSkipVerify = true
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: tc, ForceAttemptHTTP2: true}}, nil
}

type authInterceptor struct{ token string }

func (a authInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		if a.token != "" {
			req.Header().Set("Authorization", "Bearer "+a.token)
		}
		return next(ctx, req)
	}
}
func (a authInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		conn := next(ctx, spec)
		if a.token != "" {
			conn.RequestHeader().Set("Authorization", "Bearer "+a.token)
		}
		return conn
	}
}
func (a authInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}

// Clients bundles the service clients.
type Clients struct {
	Cluster aetherixv1connect.ClusterServiceClient
	Machine aetherixv1connect.MachineServiceClient
	Project aetherixv1connect.ProjectServiceClient
	Service aetherixv1connect.ServiceServiceClient
	Deploy  aetherixv1connect.DeployServiceClient
	Log     aetherixv1connect.LogServiceClient
}

func newClients() (*Clients, error) {
	c, err := resolveContext()
	if err != nil {
		return nil, err
	}
	return clientsFor(c)
}

func clientsFor(c *Context) (*Clients, error) {
	hc, err := c.httpClient()
	if err != nil {
		return nil, err
	}
	opt := connect.WithInterceptors(authInterceptor{c.Token})
	return &Clients{
		Cluster: aetherixv1connect.NewClusterServiceClient(hc, c.URL, opt),
		Machine: aetherixv1connect.NewMachineServiceClient(hc, c.URL, opt),
		Project: aetherixv1connect.NewProjectServiceClient(hc, c.URL, opt),
		Service: aetherixv1connect.NewServiceServiceClient(hc, c.URL, opt),
		Deploy:  aetherixv1connect.NewDeployServiceClient(hc, c.URL, opt),
		Log:     aetherixv1connect.NewLogServiceClient(hc, c.URL, opt),
	}, nil
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	return id
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t).Round(time.Second)
	if d < time.Second {
		return "now"
	}
	return d.String() + " ago"
}

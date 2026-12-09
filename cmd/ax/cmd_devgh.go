package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/gen/aetherix/v1/aetherixv1connect"
	"github.com/aetherix/aetherixcloud/internal/devcluster"
	"github.com/spf13/cobra"
)

func githubClient(c *Context) (aetherixv1connect.GitHubServiceClient, error) {
	hc, err := c.httpClient()
	if err != nil {
		return nil, err
	}
	return aetherixv1connect.NewGitHubServiceClient(hc, c.URL, connect.WithInterceptors(authInterceptor{c.Token})), nil
}

// ---- ax dev trust

// caSearchDirs are searched inside node-1 for Caddy's internal root CA.
var caSearchDirs = []string{"/data", "/root/.local/share/caddy", "/var/lib/caddy", "/var/lib/aetherix"}

// findCAScript prints the path of Caddy's local root CA inside a node.
func findCAScript() string {
	return "find " + strings.Join(caSearchDirs, " ") + ` -path '*pki/authorities/local/root.crt' 2>/dev/null | head -n 1`
}

// trustCommands returns the commands that install certPath into the OS
// trust store. The commands need elevated rights (sudo / admin shell).
func trustCommands(goos, certPath string) ([][]string, error) {
	switch goos {
	case "darwin":
		return [][]string{{"sudo", "security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", certPath}}, nil
	case "linux":
		if _, err := os.Stat("/etc/pki/ca-trust/source/anchors"); err == nil { // RHEL / Fedora
			return [][]string{{"sudo", "cp", certPath, "/etc/pki/ca-trust/source/anchors/aetherix-dev-ca.crt"}, {"sudo", "update-ca-trust"}}, nil
		}
		return [][]string{{"sudo", "cp", certPath, "/usr/local/share/ca-certificates/aetherix-dev-ca.crt"}, {"sudo", "update-ca-certificates"}}, nil
	case "windows":
		return [][]string{{"certutil", "-addstore", "-f", "ROOT", certPath}}, nil
	}
	return nil, fmt.Errorf("unsupported OS %q: install %s into your trust store manually", goos, certPath)
}

func devTrustCmd(newCluster func() (*devcluster.Cluster, error)) *cobra.Command {
	var out string
	var printOnly bool
	c := &cobra.Command{
		Use:   "trust",
		Short: "Install the dev cluster's local HTTPS root CA (Caddy internal CA) in the OS trust store",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dc, err := newCluster()
			if err != nil {
				return err
			}
			defer dc.Close()
			ctx := cmd.Context()
			p, err := dc.Exec(ctx, 1, findCAScript())
			if err != nil {
				return fmt.Errorf("search node-1 for the Caddy root CA: %w", err)
			}
			p = strings.TrimSpace(p)
			if p == "" {
				return errors.New("Caddy's local root CA was not found on node-1: is ingress running and has it served a *.localhost certificate yet? (open https://<service>.localhost once)")
			}
			pemOut, err := dc.Exec(ctx, 1, "cat "+p)
			if err != nil {
				return err
			}
			if !strings.Contains(pemOut, "BEGIN CERTIFICATE") {
				return fmt.Errorf("unexpected content in %s", p)
			}
			if out == "" {
				home, _ := os.UserHomeDir()
				out = filepath.Join(home, ".config", "aetherix", "dev-root-ca.crt")
			}
			if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(out, []byte(pemOut), 0o644); err != nil {
				return err
			}
			fmt.Printf("saved root CA to %s\n", out)
			cmds, err := trustCommands(goos(), out)
			if err != nil {
				return err
			}
			for _, a := range cmds {
				fmt.Printf("$ %s\n", strings.Join(a, " "))
				if printOnly {
					continue
				}
				x := exec.CommandContext(ctx, a[0], a[1:]...)
				x.Stdin, x.Stdout, x.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := x.Run(); err != nil {
					return fmt.Errorf("%s: %w (run it yourself with the right privileges)", a[0], err)
				}
			}
			if !printOnly {
				fmt.Println("trusted. Restart your browser to pick it up. Firefox keeps its own store: import the file under Settings > Certificates.")
			}
			return nil
		},
	}
	c.Flags().StringVar(&out, "out", "", "where to save the CA certificate (default ~/.config/aetherix/dev-root-ca.crt)")
	c.Flags().BoolVar(&printOnly, "print", false, "only print the install commands")
	return c
}

// ---- ax dev tunnel

var tunnelURLRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// extractTunnelURL finds the quick-tunnel URL in cloudflared output.
func extractTunnelURL(line string) string { return tunnelURLRe.FindString(line) }

const webhookPath = "/api/github/webhook"

// tunnelTarget is the local URL a tunnel should forward to: the API listener
// of the context (it serves the webhook endpoint itself).
func tunnelTarget(c *Context) (string, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid context URL %q", c.URL)
	}
	host := u.Hostname()
	if host == "" || host == "127.0.0.1" || host == "::1" {
		host = "localhost"
	}
	port := u.Port()
	if port == "" {
		port = "8443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	return u.Scheme + "://" + host + ":" + port, nil
}

func devTunnelCmd() *cobra.Command {
	var smee string
	c := &cobra.Command{
		Use:   "tunnel",
		Short: "Expose the webhook endpoint with a cloudflared quick tunnel (or smee.io) and point the GitHub App at it",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cctx, err := resolveContext()
			if err != nil {
				return err
			}
			gh, err := githubClient(cctx)
			if err != nil {
				return err
			}
			target, err := tunnelTarget(cctx)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			var proc *exec.Cmd
			var public string
			if smee != "" {
				if _, err := exec.LookPath("npx"); err != nil {
					return errors.New("smee needs Node.js (npx smee-client); install it or use the default cloudflared tunnel")
				}
				public = strings.TrimRight(smee, "/")
				proc = exec.CommandContext(ctx, "npx", "--yes", "smee-client", "--url", smee, "--target", target+webhookPath)
				proc.Env = append(os.Environ(), "NODE_TLS_REJECT_UNAUTHORIZED=0") // dev cluster CA is not in Node's store
				proc.Stdout, proc.Stderr = os.Stdout, os.Stderr
				if err := proc.Start(); err != nil {
					return err
				}
			} else {
				if _, err := exec.LookPath("cloudflared"); err != nil {
					return errors.New("cloudflared not found: install it (https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/) or pass --smee <channel url>")
				}
				args := []string{"tunnel", "--no-autoupdate", "--url", target}
				if strings.HasPrefix(target, "https://") {
					args = append(args, "--no-tls-verify") // cluster-CA certificate
				}
				proc = exec.CommandContext(ctx, "cloudflared", args...)
				stderr, err := proc.StderrPipe()
				if err != nil {
					return err
				}
				proc.Stdout = os.Stdout
				if err := proc.Start(); err != nil {
					return err
				}
				found := make(chan string, 1)
				go func() {
					sc := bufio.NewScanner(stderr)
					sent := false
					for sc.Scan() {
						fmt.Fprintln(os.Stderr, sc.Text())
						if u := extractTunnelURL(sc.Text()); u != "" && !sent {
							sent = true
							found <- u
						}
					}
				}()
				select {
				case public = <-found:
				case <-time.After(60 * time.Second):
					cancel()
					_ = proc.Wait()
					return errors.New("cloudflared did not report a tunnel URL within 60s")
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			hook := public + webhookPath
			if smee != "" {
				hook = public // the smee channel URL itself is the webhook URL
			}
			if _, err := gh.SetWebhookUrl(ctx, connect.NewRequest(&v1.SetWebhookUrlRequest{Url: hook})); err != nil {
				cancel()
				_ = proc.Wait()
				return fmt.Errorf("update the GitHub App webhook URL: %w (is the App set up? see the dashboard GitHub settings)", err)
			}
			fmt.Printf("\nGitHub webhooks now go to %s -> %s%s\nPress Ctrl-C to stop.\n", hook, target, webhookPath)
			err = proc.Wait()
			if ctx.Err() != nil {
				return nil
			}
			return err
		},
	}
	c.Flags().StringVar(&smee, "smee", "", "use a smee.io channel URL instead of cloudflared")
	return c
}

// ---- ax dev push

func devPushCmd() *cobra.Command {
	var ref, project string
	var noLogs bool
	c := &cobra.Command{
		Use:   "push SERVICE",
		Short: "Simulate a push: build and deploy the latest commit of the service's GitHub branch",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cctx, err := resolveContext()
			if err != nil {
				return err
			}
			cl, err := clientsFor(cctx)
			if err != nil {
				return err
			}
			gh, err := githubClient(cctx)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			svc, err := findService(ctx, cl, args[0], project)
			if err != nil {
				return err
			}
			r, err := gh.SimulatePush(ctx, connect.NewRequest(&v1.SimulatePushRequest{ServiceId: svc.Id, Ref: ref}))
			if err != nil {
				return err
			}
			fmt.Printf("build %s queued for commit %s\n", r.Msg.BuildId, r.Msg.CommitSha)
			if noLogs {
				return nil
			}
			if err := followBuildLogs(ctx, cl, r.Msg.BuildId, os.Stdout); err != nil {
				return err
			}
			// The build creates a deployment on success: wait for it.
			deadline := time.Now().Add(30 * time.Second)
			for time.Now().Before(deadline) {
				ds, err := cl.Deploy.ListDeployments(ctx, connect.NewRequest(&v1.ListDeploymentsRequest{ServiceId: svc.Id, Limit: 10}))
				if err == nil {
					for _, d := range ds.Msg.Deployments {
						if d.BuildId == r.Msg.BuildId {
							return waitDeployments(ctx, cl, []*v1.Deployment{d})
						}
					}
				}
				time.Sleep(time.Second)
			}
			return errors.New("build finished but no deployment appeared (did the build fail?)")
		},
	}
	c.Flags().StringVar(&ref, "ref", "", "branch, tag or SHA (default: the service's branch)")
	c.Flags().StringVarP(&project, "project", "p", "", "project (to disambiguate)")
	c.Flags().BoolVar(&noLogs, "no-logs", false, "do not stream build logs")
	return c
}

// followBuildLogs streams build logs until the build ends.
func followBuildLogs(ctx context.Context, cl *Clients, buildID string, out io.Writer) error {
	st, err := cl.Log.StreamBuildLogs(ctx, connect.NewRequest(&v1.StreamBuildLogsRequest{BuildId: buildID, Follow: true}))
	if err != nil {
		return err
	}
	defer st.Close()
	for st.Receive() {
		fmt.Fprintln(out, st.Msg().Line)
	}
	return st.Err()
}

func goos() string { return runtime.GOOS }

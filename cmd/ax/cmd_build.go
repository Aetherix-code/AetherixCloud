package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/build"
	"github.com/spf13/cobra"
)

// ensureService returns the service called name, creating it (and the
// project) for local sources when it does not exist yet.
func ensureService(ctx context.Context, cl *Clients, name, project, builder string, port int) (*v1.Service, error) {
	if s, err := findService(ctx, cl, name, project); err == nil {
		return s, nil
	} else if connect.CodeOf(err) != connect.CodeNotFound {
		return nil, err
	}
	if project == "" {
		project = "default"
	}
	if _, err := cl.Project.CreateProject(ctx, connect.NewRequest(&v1.CreateProjectRequest{Name: project})); err != nil &&
		connect.CodeOf(err) != connect.CodeAlreadyExists {
		return nil, fmt.Errorf("create project %q: %w", project, err)
	}
	spec := &v1.ServiceSpec{Source: &v1.ServiceSource{UploadId: "cli"}, Replicas: 1, Build: &v1.BuildSpec{Builder: builder}}
	if port > 0 {
		spec.Ports = []*v1.ServicePort{{ContainerPort: int32(port), Protocol: v1.PortProtocol_PORT_PROTOCOL_TCP, Mode: "https"}}
	}
	r, err := cl.Service.CreateService(ctx, connect.NewRequest(&v1.CreateServiceRequest{Project: project, Name: name, Spec: spec}))
	if err != nil {
		return nil, fmt.Errorf("create service %q: %w", name, err)
	}
	if port > 0 && r.Msg.Service != nil {
		if _, err := cl.Project.SetVariables(ctx, connect.NewRequest(&v1.SetVariablesRequest{
			EnvironmentId: r.Msg.Service.EnvironmentId,
			ServiceId:     r.Msg.Service.Id,
			Variables:     []*v1.Variable{{Key: "PORT", Value: fmt.Sprint(port)}},
		})); err != nil {
			return nil, fmt.Errorf("set PORT: %w", err)
		}
	}
	fmt.Fprintf(os.Stderr, "created service %s in project %s\n", name, project)
	return r.Msg.Service, nil
}

// streamBuild POSTs body to a builder endpoint, copies the streamed build log
// to out and returns the final result line.
func streamBuild(ctx context.Context, c *Context, path string, q url.Values, body io.Reader, contentType string, out io.Writer) (*build.UploadResult, error) {
	hc, err := c.httpClient()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+path+"?"+q.Encode(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	var res *build.UploadResult
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if js, ok := strings.CutPrefix(line, build.ResultPrefix); ok {
			var r build.UploadResult
			if err := json.Unmarshal([]byte(js), &r); err == nil {
				res = &r
			}
			continue
		}
		fmt.Fprintln(out, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if res == nil {
		return nil, errors.New("build stream ended without a result (builder disconnected?)")
	}
	if res.Error != "" {
		return res, errors.New(res.Error)
	}
	return res, nil
}

func upCmd() *cobra.Command {
	var service, project, builder string
	var port int
	var noWait bool
	c := &cobra.Command{
		Use:   "up [DIR]",
		Short: "Upload a folder to a builder node, build it (Dockerfile or Railpack) and deploy",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			if st, err := os.Stat(abs); err != nil || !st.IsDir() {
				return fmt.Errorf("%s is not a directory", dir)
			}
			if service == "" {
				service = filepath.Base(abs)
			}
			cctx, err := resolveContext()
			if err != nil {
				return err
			}
			cl, err := clientsFor(cctx)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			svc, err := ensureService(ctx, cl, service, project, builder, port)
			if err != nil {
				return err
			}
			// Stream the tarball: no temp file, no buffering of the whole source.
			pr, pw := io.Pipe()
			go func() { pw.CloseWithError(build.TarDir(pw, abs, build.ReadIgnore(abs))) }()
			fmt.Fprintf(os.Stderr, "uploading %s to build %s ...\n", abs, svc.Name)
			res, err := streamBuild(ctx, cctx, build.UploadPath, url.Values{"service": {svc.Id}}, pr, "application/gzip", os.Stdout)
			if err != nil {
				return err
			}
			fmt.Printf("built %s\n", res.Image)
			if res.DeploymentID == "" || noWait {
				return nil
			}
			return waitDeployments(ctx, cl, []*v1.Deployment{{Id: res.DeploymentID}})
		},
	}
	f := c.Flags()
	f.StringVarP(&service, "service", "s", "", "service name (default: folder name; created if missing)")
	f.StringVarP(&project, "project", "p", "", "project (default: default)")
	f.StringVar(&builder, "builder", "", "force builder: dockerfile | railpack")
	f.IntVar(&port, "port", 0, "container port to publish over HTTPS when creating the service")
	f.BoolVar(&noWait, "no-wait", false, "do not wait for the deployment to become active")
	return c
}

// localBuildCommand returns the command that builds dir into image on this machine.
func localBuildCommand(dir, image, builder string) (name string, args []string, err error) {
	hasDockerfile := false
	if _, e := os.Stat(filepath.Join(dir, "Dockerfile")); e == nil {
		hasDockerfile = true
	}
	switch {
	case builder == "dockerfile" || (builder == "" && hasDockerfile):
		if !hasDockerfile {
			return "", nil, errors.New("no Dockerfile in " + dir)
		}
		return "docker", []string{"build", "-t", image, dir}, nil
	case builder == "" || builder == "railpack":
		// `railpack build` runs the same plan -> BuildKit path locally.
		return "railpack", []string{"build", dir, "--name", image}, nil
	}
	return "", nil, fmt.Errorf("unknown builder %q (dockerfile, railpack)", builder)
}

func buildCmd() *cobra.Command {
	var local, noWait bool
	var service, project, builder, tag string
	var port int
	c := &cobra.Command{
		Use:   "build [DIR]",
		Short: "Build a folder (use --local to build on this machine and push the image to the cluster)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !local {
				return errors.New("`ax build` currently requires --local; use `ax up` to build on a cluster builder node")
			}
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			if service == "" {
				service = filepath.Base(abs)
			}
			cctx, err := resolveContext()
			if err != nil {
				return err
			}
			cl, err := clientsFor(cctx)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			svc, err := ensureService(ctx, cl, service, project, builder, port)
			if err != nil {
				return err
			}
			image := "ax-local/" + strings.ToLower(service) + ":" + tag
			name, bargs, err := localBuildCommand(abs, image, builder)
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "$ %s %s\n", name, strings.Join(bargs, " "))
			bc := exec.CommandContext(ctx, name, bargs...)
			bc.Stdout, bc.Stderr = os.Stderr, os.Stderr
			if err := bc.Run(); err != nil {
				return fmt.Errorf("local build failed: %w", err)
			}
			return pushImage(ctx, cl, cctx, svc, image, noWait)
		},
	}
	f := c.Flags()
	f.BoolVar(&local, "local", false, "build on this machine (Docker / Railpack) instead of on a builder node")
	f.StringVarP(&service, "service", "s", "", "service name (default: folder name; created if missing)")
	f.StringVarP(&project, "project", "p", "", "project (default: default)")
	f.StringVar(&builder, "builder", "", "force builder: dockerfile | railpack")
	f.StringVar(&tag, "tag", "local", "local image tag")
	f.IntVar(&port, "port", 0, "container port to publish over HTTPS when creating the service")
	f.BoolVar(&noWait, "no-wait", false, "do not wait for the deployment to become active")
	return c
}

// pushImage streams `docker save image` to a builder node, which loads it,
// pushes it to its embedded registry and deploys it.
func pushImage(ctx context.Context, cl *Clients, cctx *Context, svc *v1.Service, image string, noWait bool) error {
	save := exec.CommandContext(ctx, "docker", "save", image)
	save.Stderr = os.Stderr
	pipe, err := save.StdoutPipe()
	if err != nil {
		return err
	}
	if err := save.Start(); err != nil {
		return fmt.Errorf("docker save: %w", err)
	}
	fmt.Fprintf(os.Stderr, "pushing %s to the cluster ...\n", image)
	res, perr := streamBuild(ctx, cctx, build.ImagePath, url.Values{"service": {svc.Id}}, pipe, "application/x-tar", os.Stdout)
	werr := save.Wait()
	if perr != nil {
		return perr
	}
	if werr != nil {
		return fmt.Errorf("docker save: %w", werr)
	}
	fmt.Printf("pushed %s\n", res.Image)
	if res.DeploymentID == "" || noWait {
		return nil
	}
	return waitDeployments(ctx, cl, []*v1.Deployment{{Id: res.DeploymentID}})
}

func imageCmd() *cobra.Command {
	c := &cobra.Command{Use: "image", Short: "Image operations"}
	var service, project string
	var noWait bool
	push := &cobra.Command{
		Use:   "push IMAGE",
		Short: "Push a local Docker image to a builder node's embedded registry and deploy it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if service == "" {
				return errors.New("--service is required")
			}
			cctx, err := resolveContext()
			if err != nil {
				return err
			}
			cl, err := clientsFor(cctx)
			if err != nil {
				return err
			}
			svc, err := findService(cmd.Context(), cl, service, project)
			if err != nil {
				return err
			}
			return pushImage(cmd.Context(), cl, cctx, svc, args[0], noWait)
		},
	}
	push.Flags().StringVarP(&service, "service", "s", "", "target service")
	push.Flags().StringVarP(&project, "project", "p", "", "project (to disambiguate)")
	push.Flags().BoolVar(&noWait, "no-wait", false, "do not wait for the deployment")
	c.AddCommand(push)
	return c
}

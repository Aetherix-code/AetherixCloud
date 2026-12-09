package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func readCompose(path string) ([]byte, error) {
	if path != "" {
		return os.ReadFile(path)
	}
	for _, p := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		if b, err := os.ReadFile(p); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("no compose file found (use -f)")
}

func parseVars(kvs []string, envFile string) (map[string]string, error) {
	vars := map[string]string{}
	if envFile != "" {
		b, err := os.ReadFile(envFile)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, _ := strings.Cut(line, "=")
			vars[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	for _, kv := range kvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			v = os.Getenv(k)
		}
		vars[k] = v
	}
	return vars, nil
}

func deployCmd() *cobra.Command {
	var file, project, env, envFile string
	var vars, only []string
	var prune, dry, noWait bool
	c := &cobra.Command{
		Use:   "deploy [-f compose.yaml]",
		Short: "Deploy a compose file (x- extensions supported)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			yaml, err := readCompose(file)
			if err != nil {
				return err
			}
			vs, err := parseVars(vars, envFile)
			if err != nil {
				return err
			}
			cl, err := newClients()
			if err != nil {
				return err
			}
			r, err := cl.Deploy.DeployCompose(cmd.Context(), connect.NewRequest(&v1.DeployComposeRequest{
				Project: project, Environment: env, ComposeYaml: string(yaml), Vars: vs, Services: only, Prune: prune, DryRun: dry}))
			if err != nil {
				return err
			}
			for _, w := range r.Msg.Warnings {
				fmt.Fprintln(os.Stderr, "warning:", w)
			}
			for _, s := range r.Msg.Services {
				verb := "unchanged"
				for _, d := range r.Msg.Deployments {
					if d.ServiceId == s.Id {
						verb = "deploying"
					}
				}
				if dry {
					verb = "would deploy"
				}
				fmt.Printf("%-20s %-10s %s\n", s.Name, verb, s.Spec.Image)
			}
			for _, n := range r.Msg.Removed {
				fmt.Printf("%-20s removed\n", n)
			}
			if dry || noWait {
				return nil
			}
			return waitDeployments(cmd.Context(), cl, r.Msg.Deployments)
		},
	}
	f := c.Flags()
	f.StringVarP(&file, "file", "f", "", "compose file (default: compose.yaml)")
	f.StringVarP(&project, "project", "p", "", "project (default: `name:` in the compose file)")
	f.StringVarP(&env, "env", "e", "", "environment (default: production)")
	f.StringArrayVar(&vars, "var", nil, "interpolation variable KEY=VALUE")
	f.StringVar(&envFile, "env-file", "", "dotenv file for interpolation")
	f.StringSliceVar(&only, "service", nil, "deploy only these services")
	f.BoolVar(&prune, "prune", false, "remove services not in the file")
	f.BoolVar(&dry, "dry-run", false, "show what would change")
	f.BoolVar(&noWait, "no-wait", false, "do not wait for deployments to become active")
	return c
}

func waitDeployments(ctx context.Context, cl *Clients, deps []*v1.Deployment) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for _, d := range deps {
		st, err := cl.Deploy.WatchDeployment(ctx, connect.NewRequest(&v1.WatchDeploymentRequest{DeploymentId: d.Id}))
		if err != nil {
			return err
		}
		for st.Receive() {
			m := st.Msg()
			fmt.Printf("  %s: %s\n", shortID(m.Id), strings.ToLower(strings.TrimPrefix(m.Status.String(), "DEPLOYMENT_STATUS_")))
			if m.Status == v1.DeploymentStatus_DEPLOYMENT_STATUS_FAILED {
				return fmt.Errorf("deployment %s failed: %s", shortID(m.Id), m.StatusMessage)
			}
		}
		if err := st.Err(); err != nil {
			return err
		}
	}
	return nil
}

func statusCmd() *cobra.Command {
	return &cobra.Command{Use: "status", Short: "Cluster status", RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		r, err := cl.Cluster.GetStatus(cmd.Context(), connect.NewRequest(&v1.GetStatusRequest{}))
		if err != nil {
			return err
		}
		m := r.Msg
		fmt.Printf("cluster:  %s (%s)\nmachines: %d up, %d suspect, %d down\nservices: %d\nreplicas: %d/%d running\nserved by %s, version %s\n",
			m.Cluster.GetName(), m.Cluster.GetNetwork(), m.MachinesUp, m.MachinesSuspect, m.MachinesDown, m.ServicesTotal,
			m.ReplicasRunning, m.ReplicasDesired, shortID(m.ServedBy), m.Version)
		return nil
	}}
}

func psCmd() *cobra.Command {
	var project string
	var replicas bool
	c := &cobra.Command{Use: "ps", Short: "List services and replicas", RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		lr, err := cl.Service.ListServices(ctx, connect.NewRequest(&v1.ListServicesRequest{Project: project}))
		if err != nil {
			return err
		}
		pr, _ := cl.Project.ListProjects(ctx, connect.NewRequest(&v1.ListProjectsRequest{}))
		pname := map[string]string{}
		if pr != nil {
			for _, p := range pr.Msg.Projects {
				pname[p.Id] = p.Name
			}
		}
		mr, _ := cl.Machine.ListMachines(ctx, connect.NewRequest(&v1.ListMachinesRequest{}))
		mname := map[string]string{}
		if mr != nil {
			for _, m := range mr.Msg.Machines {
				mname[m.Id] = m.Name
			}
		}
		rr, err := cl.Service.ListReplicas(ctx, connect.NewRequest(&v1.ListReplicasRequest{}))
		if err != nil {
			return err
		}
		bySvc := map[string][]*v1.Replica{}
		for _, r := range rr.Msg.Replicas {
			if r.DesiredRunning {
				bySvc[r.ServiceId] = append(bySvc[r.ServiceId], r)
			}
		}
		svcs := lr.Msg.Services
		sort.Slice(svcs, func(i, j int) bool {
			if pname[svcs[i].ProjectId] != pname[svcs[j].ProjectId] {
				return pname[svcs[i].ProjectId] < pname[svcs[j].ProjectId]
			}
			return svcs[i].Name < svcs[j].Name
		})
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		if replicas {
			fmt.Fprintln(tw, "PROJECT\tSERVICE\tREPLICA\tMACHINE\tSTATE\tIP\tMESSAGE")
		} else {
			fmt.Fprintln(tw, "PROJECT\tSERVICE\tIMAGE\tMODE\tREPLICAS")
		}
		for _, s := range svcs {
			reps := bySvc[s.Id]
			run := 0
			for _, r := range reps {
				if r.State == v1.ReplicaState_REPLICA_STATE_RUNNING {
					run++
				}
			}
			if replicas {
				for _, r := range reps {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", pname[s.ProjectId], s.Name, shortID(r.Id), mname[r.MachineId],
						strings.ToLower(strings.TrimPrefix(r.State.String(), "REPLICA_STATE_")), r.ContainerIp, r.Message)
				}
				continue
			}
			want := strconv.Itoa(int(s.Spec.GetReplicas()))
			mode := "replicated"
			if s.Spec.GetMode() == v1.ServiceMode_SERVICE_MODE_GLOBAL {
				mode, want = "global", strconv.Itoa(len(reps))
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d/%s\n", pname[s.ProjectId], s.Name, s.Spec.GetImage(), mode, run, want)
		}
		return tw.Flush()
	}}
	c.Flags().StringVarP(&project, "project", "p", "", "only this project")
	c.Flags().BoolVarP(&replicas, "replicas", "r", false, "list replicas")
	return c
}

// findService resolves a name (or ID) to a service ID.
func findService(ctx context.Context, cl *Clients, name, project string) (*v1.Service, error) {
	r, err := cl.Service.GetService(ctx, connect.NewRequest(&v1.GetServiceRequest{Service: name, Project: project}))
	if err != nil {
		return nil, err
	}
	return r.Msg.Service, nil
}

func logsCmd() *cobra.Command {
	var project string
	var follow bool
	var tail int32
	c := &cobra.Command{Use: "logs SERVICE", Short: "Stream service logs (all replicas)", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		svc, err := findService(ctx, cl, args[0], project)
		if err != nil {
			return err
		}
		st, err := cl.Log.StreamLogs(ctx, connect.NewRequest(&v1.StreamLogsRequest{ServiceId: svc.Id, Follow: follow, Tail: tail, Timestamps: true}))
		if err != nil {
			return err
		}
		for st.Receive() {
			e := st.Msg()
			ts := ""
			if e.Time != nil && e.Time.IsValid() {
				ts = e.Time.AsTime().Format("15:04:05") + " "
			}
			fmt.Printf("%s[%s] %s\n", ts, shortID(e.ReplicaId), e.Line)
		}
		if err := st.Err(); err != nil && ctx.Err() == nil {
			return err
		}
		return nil
	}}
	c.Flags().StringVarP(&project, "project", "p", "", "project (to disambiguate)")
	c.Flags().BoolVarP(&follow, "follow", "f", false, "follow output")
	c.Flags().Int32Var(&tail, "tail", 100, "lines from the end (-1 = all)")
	return c
}

func execCmd() *cobra.Command {
	var project, replica string
	var tty, stdin bool
	c := &cobra.Command{Use: "exec [flags] SERVICE -- COMMAND [ARGS...]", Short: "Run a command in a service replica", Args: cobra.MinimumNArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		svc, err := findService(ctx, cl, args[0], project)
		if err != nil {
			return err
		}
		fd := int(os.Stdin.Fd())
		isTerm := term.IsTerminal(fd)
		if tty && !isTerm {
			return errors.New("-t requires a terminal on stdin")
		}
		start := &v1.ExecStart{ServiceId: svc.Id, ReplicaId: replica, Command: args[1:], Tty: tty, Stdin: stdin || tty}
		if tty {
			start.Cols, start.Rows = 80, 24
			if w, h, err := term.GetSize(fd); err == nil {
				start.Cols, start.Rows = int32(w), int32(h)
			}
			old, err := term.MakeRaw(fd)
			if err == nil {
				defer term.Restore(fd, old)
			}
		}
		stream := cl.Service.Exec(ctx)
		if err := stream.Send(&v1.ExecRequest{Msg: &v1.ExecRequest_Start{Start: start}}); err != nil {
			return err
		}
		if start.Stdin {
			go func() {
				buf := make([]byte, 4096)
				for {
					n, err := os.Stdin.Read(buf)
					if n > 0 {
						if stream.Send(&v1.ExecRequest{Msg: &v1.ExecRequest_Stdin{Stdin: append([]byte(nil), buf[:n]...)}}) != nil {
							return
						}
					}
					if err != nil {
						_ = stream.CloseRequest()
						return
					}
				}
			}()
		} else {
			_ = stream.CloseRequest()
		}
		exit := 0
		for {
			m, err := stream.Receive()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return err
			}
			switch x := m.Msg.(type) {
			case *v1.ExecResponse_Stdout:
				os.Stdout.Write(x.Stdout)
			case *v1.ExecResponse_Stderr:
				os.Stderr.Write(x.Stderr)
			case *v1.ExecResponse_ExitCode:
				exit = int(x.ExitCode)
			}
		}
		if exit != 0 {
			if tty {
				term.Restore(fd, nil)
			}
			os.Exit(exit)
		}
		return nil
	}}
	c.Flags().StringVarP(&project, "project", "p", "", "project (to disambiguate)")
	c.Flags().StringVar(&replica, "replica", "", "replica ID (default: any running)")
	c.Flags().BoolVarP(&tty, "tty", "t", false, "allocate a TTY")
	c.Flags().BoolVarP(&stdin, "interactive", "i", false, "keep stdin open")
	return c
}

func scaleCmd() *cobra.Command {
	var project string
	c := &cobra.Command{Use: "scale SERVICE=N [SERVICE=N...]", Short: "Set replica counts", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		// also accept `ax scale web 3`
		if len(args) == 2 && !strings.Contains(args[0], "=") {
			args = []string{args[0] + "=" + args[1]}
		}
		for _, a := range args {
			name, n, ok := strings.Cut(a, "=")
			cnt, err := strconv.Atoi(n)
			if !ok || err != nil || cnt < 0 {
				return fmt.Errorf("invalid argument %q (want SERVICE=N)", a)
			}
			svc, err := findService(cmd.Context(), cl, name, project)
			if err != nil {
				return err
			}
			if _, err := cl.Service.ScaleService(cmd.Context(), connect.NewRequest(&v1.ScaleServiceRequest{ServiceId: svc.Id, Replicas: int32(cnt)})); err != nil {
				return err
			}
			fmt.Printf("%s scaled to %d\n", name, cnt)
		}
		return nil
	}}
	c.Flags().StringVarP(&project, "project", "p", "", "project (to disambiguate)")
	return c
}

func projectCmd() *cobra.Command {
	c := &cobra.Command{Use: "project", Short: "Manage projects"}
	c.AddCommand(&cobra.Command{Use: "create NAME", Args: cobra.ExactArgs(1), Short: "Create a project", RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		_, err = cl.Project.CreateProject(cmd.Context(), connect.NewRequest(&v1.CreateProjectRequest{Name: args[0]}))
		return err
	}}, &cobra.Command{Use: "ls", Short: "List projects", RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		r, err := cl.Project.ListProjects(cmd.Context(), connect.NewRequest(&v1.ListProjectsRequest{}))
		if err != nil {
			return err
		}
		for _, p := range r.Msg.Projects {
			fmt.Println(p.Name)
		}
		return nil
	}})
	return c
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/cluster"
	"github.com/spf13/cobra"
)

func machineCmd() *cobra.Command {
	c := &cobra.Command{Use: "machine", Aliases: []string{"machines", "m"}, Short: "Manage machines"}
	c.AddCommand(machineInit(), machineAdd(), machineLs(), machineToken(), machineRm(), machineCordon(false), machineCordon(true), machineDrain())
	return c
}

// ssh runs a remote command via the system ssh client.
func ssh(ctx context.Context, target string, remote string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ssh", "-o", "StrictHostKeyChecking=accept-new", target, remote)
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func hostOf(target string) string {
	if i := strings.LastIndexByte(target, '@'); i >= 0 {
		return target[i+1:]
	}
	return target
}

func machineInit() *cobra.Command {
	var name, clusterName, ctxName, dataDir, fromBackup string
	var advertise []string
	var noStart bool
	c := &cobra.Command{
		Use:   "init [user@host]",
		Short: "Create a new cluster on this machine or on a remote host over SSH",
		Long: `Without arguments the cluster identity is created on THIS machine (writes --data-dir).
With user@host, aetherixd must already be installed there (deploy/install.sh); the
cluster is created over SSH, the daemon is started with systemd and a CLI context is saved.

Pass --from-backup FILE.snapshot for disaster recovery (version ≥ 2 snapshot).
Remote init with --from-backup requires the file already on the remote host.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				opts := cluster.InitOptions{ClusterName: clusterName, MachineName: name, Advertise: advertise}
				var st *cluster.NodeState
				var token string
				var err error
				if fromBackup != "" {
					st, token, err = cluster.InitFromBackup(dataDir, fromBackup, opts)
				} else {
					st, token, err = cluster.Init(opts)
				}
				if err != nil {
					return err
				}
				if err := st.Save(dataDir); err != nil {
					return err
				}
				host := "localhost"
				if len(advertise) > 0 {
					host = advertise[0]
				}
				msg := fmt.Sprintf("Cluster initialised in %s. Start it with: aetherixd run --data-dir %s\n", dataDir, dataDir)
				if fromBackup != "" {
					msg += "Snapshot will be applied on first daemon start; rejoin other machines afterwards.\n"
				}
				return saveContext(ctxName, &Context{URL: fmt.Sprintf("https://%s:%d", host, st.APIPort), Token: token, CAPEM: st.CACertPEM}, msg)
			}
			host := hostOf(args[0])
			adv := advertise
			if len(adv) == 0 {
				adv = []string{host}
			}
			remote := fmt.Sprintf("sudo aetherixd init --json --name %q --cluster-name %q", name, clusterName)
			for _, a := range adv {
				remote += " --advertise " + a
			}
			if fromBackup != "" {
				remote += fmt.Sprintf(" --from-backup %q", fromBackup)
			}
			out, err := ssh(cmd.Context(), args[0], remote)
			if err != nil {
				return fmt.Errorf("remote init failed: %w", err)
			}
			var res struct {
				AdminToken string `json:"admin_token"`
				CAPEM      string `json:"ca_pem"`
				APIURL     string `json:"api_url"`
			}
			if err := json.Unmarshal(out, &res); err != nil {
				return fmt.Errorf("unexpected init output %q: %w", out, err)
			}
			if !noStart {
				if _, err := ssh(cmd.Context(), args[0], "sudo systemctl enable --now aetherixd"); err != nil {
					return fmt.Errorf("start daemon: %w", err)
				}
			}
			return saveContext(ctxName, &Context{URL: res.APIURL, Token: res.AdminToken, CAPEM: res.CAPEM},
				fmt.Sprintf("Cluster %q initialised on %s.\n", clusterName, args[0]))
		},
	}
	f := c.Flags()
	f.StringVar(&name, "name", "node-1", "machine name")
	f.StringVar(&clusterName, "cluster-name", "aetherix", "cluster name")
	f.StringVar(&ctxName, "context-name", "default", "name of the CLI context to create")
	f.StringVar(&dataDir, "data-dir", "/var/lib/aetherix", "data dir (local init)")
	f.StringSliceVar(&advertise, "advertise", nil, "public IPs/hostnames (default: the SSH host)")
	f.StringVar(&fromBackup, "from-backup", "", "restore from a .snapshot on first start (DR)")
	f.BoolVar(&noStart, "no-start", false, "do not start the systemd service")
	return c
}

func saveContext(name string, ctx *Context, msg string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	cfg.Contexts[name] = ctx
	cfg.Current = name
	if err := cfg.save(); err != nil {
		return err
	}
	fmt.Print(msg)
	fmt.Printf("Context %q saved (API %s).\n", name, ctx.URL)
	return nil
}

func machineAdd() *cobra.Command {
	var name string
	var advertise []string
	var printOnly bool
	c := &cobra.Command{
		Use:   "add [user@host]",
		Short: "Add a machine to the cluster",
		Long: `With user@host: mints a join token and runs "aetherixd join" + systemd start there over SSH.
Without: prints a join token and the command to run on the new machine.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := newClients()
			if err != nil {
				return err
			}
			tr, err := cl.Machine.CreateJoinToken(cmd.Context(), connect.NewRequest(&v1.CreateJoinTokenRequest{MachineName: name}))
			if err != nil {
				return err
			}
			if len(args) == 0 || printOnly {
				fmt.Println("Join token (valid 1 hour):\n  " + tr.Msg.Token)
				fmt.Println("\nOn the new machine:\n  sudo aetherixd join --token <token> --advertise <public-ip> && sudo systemctl enable --now aetherixd")
				fmt.Println("or\n  " + tr.Msg.InstallCommand)
				return nil
			}
			adv := advertise
			if len(adv) == 0 {
				adv = []string{hostOf(args[0])}
			}
			remote := "sudo aetherixd join --token " + tr.Msg.Token
			for _, a := range adv {
				remote += " --advertise " + a
			}
			if name != "" {
				remote += " --name " + name
			}
			if _, err := ssh(cmd.Context(), args[0], remote+" && sudo systemctl enable --now aetherixd"); err != nil {
				return fmt.Errorf("remote join failed: %w", err)
			}
			fmt.Printf("Machine %s joined the cluster.\n", args[0])
			return nil
		},
	}
	c.Flags().StringVar(&name, "name", "", "machine name")
	c.Flags().StringSliceVar(&advertise, "advertise", nil, "public IPs/hostnames (default: the SSH host)")
	c.Flags().BoolVar(&printOnly, "print", false, "only print the token and instructions")
	return c
}

func machineLs() *cobra.Command {
	return &cobra.Command{Use: "ls", Aliases: []string{"list"}, Short: "List machines", RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		r, err := cl.Machine.ListMachines(cmd.Context(), connect.NewRequest(&v1.ListMachinesRequest{}))
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tID\tSTATE\tSUBNET\tROLES\tFLAGS\tLAST SEEN")
		for _, m := range r.Msg.Machines {
			var roles []string
			for _, ro := range m.Roles {
				roles = append(roles, strings.ToLower(strings.TrimPrefix(ro.String(), "MACHINE_ROLE_")))
			}
			var flags []string
			if m.Cordoned {
				flags = append(flags, "cordoned")
			}
			if m.Draining {
				flags = append(flags, "draining")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.Name, shortID(m.Id),
				strings.ToLower(strings.TrimPrefix(m.State.String(), "MACHINE_STATE_")), m.Subnet,
				strings.Join(roles, ","), strings.Join(flags, ","), ago(m.LastSeen.AsTime()))
		}
		return tw.Flush()
	}}
}

func machineToken() *cobra.Command {
	return &cobra.Command{Use: "token", Short: "Print a new join token", RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		tr, err := cl.Machine.CreateJoinToken(cmd.Context(), connect.NewRequest(&v1.CreateJoinTokenRequest{}))
		if err != nil {
			return err
		}
		fmt.Println(tr.Msg.Token)
		return nil
	}}
}

func machineRm() *cobra.Command {
	var force bool
	c := &cobra.Command{Use: "rm MACHINE", Short: "Remove a machine from the cluster", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		_, err = cl.Machine.RemoveMachine(cmd.Context(), connect.NewRequest(&v1.RemoveMachineRequest{Machine: args[0], Force: force}))
		return err
	}}
	c.Flags().BoolVar(&force, "force", false, "remove even if replicas are assigned")
	return c
}

func machineCordon(un bool) *cobra.Command {
	use, short := "cordon MACHINE", "Stop scheduling new replicas on a machine"
	if un {
		use, short = "uncordon MACHINE", "Allow scheduling on a machine again"
	}
	return &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		_, err = cl.Machine.CordonMachine(cmd.Context(), connect.NewRequest(&v1.CordonMachineRequest{Machine: args[0], Cordoned: !un}))
		return err
	}}
}

func machineDrain() *cobra.Command {
	return &cobra.Command{Use: "drain MACHINE", Short: "Cordon and move reschedulable replicas elsewhere", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := newClients()
		if err != nil {
			return err
		}
		r, err := cl.Machine.DrainMachine(cmd.Context(), connect.NewRequest(&v1.DrainMachineRequest{Machine: args[0]}))
		if err != nil {
			return err
		}
		fmt.Printf("draining: %d replicas moving, %d services stranded (not reschedulable)\n", r.Msg.ReplicasMoved, len(r.Msg.StrandedServiceIds))
		return nil
	}}
}

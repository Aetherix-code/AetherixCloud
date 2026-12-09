package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/aetherix/aetherixcloud/internal/devcluster"
	"github.com/spf13/cobra"
)

func devCmd() *cobra.Command {
	var o devcluster.Options
	newCluster := func() (*devcluster.Cluster, error) {
		o.Out = os.Stdout
		if o.RepoDir == "" {
			o.RepoDir = findRepoDir()
		}
		return devcluster.New(o)
	}
	c := &cobra.Command{Use: "dev", Short: "Local multi-node playground (Docker-in-Docker nodes)"}
	c.PersistentFlags().StringVar(&o.Image, "image", "", "node image (default "+devcluster.DefaultImage+")")

	up := &cobra.Command{Use: "up", Short: "Start a local cluster", RunE: func(cmd *cobra.Command, _ []string) error {
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		res, err := dc.Up(cmd.Context())
		if err != nil {
			return err
		}
		ctx := &Context{URL: res.State.APIURL, Token: res.State.AdminToken, CAPEM: res.State.CAPEM, ServerName: "127.0.0.1"}
		if err := saveContext("dev", ctx, fmt.Sprintf("\nCluster up with %d nodes.\n", len(res.Nodes))); err != nil {
			return err
		}
		fmt.Printf("Dashboard/API: %s\nAdmin token:   %s\nTry: ax machine ls && ax deploy -f examples/compose.yaml\n", res.State.APIURL, res.State.AdminToken)
		return nil
	}}
	up.Flags().IntVar(&o.Nodes, "nodes", 3, "number of nodes")
	up.Flags().BoolVar(&o.Build, "build", false, "rebuild the node image")
	up.Flags().IntVar(&o.APIHostPort, "api-port", 0, "host port for node-1 API (default 8443)")
	up.Flags().IntVar(&o.HTTPHostPort, "http-port", 0, "host port for node-1 :80 (default 80)")
	up.Flags().IntVar(&o.HTTPSHostPort, "https-port", 0, "host port for node-1 :443 (default 443)")
	up.Flags().StringVar(&o.ClusterName, "name", "dev", "cluster name")

	var volumes bool
	down := &cobra.Command{Use: "down", Short: "Stop and remove the local cluster", RunE: func(cmd *cobra.Command, _ []string) error {
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		return dc.Down(cmd.Context(), volumes)
	}}
	down.Flags().BoolVarP(&volumes, "volumes", "v", false, "also delete node data volumes")

	nodeCmd := func(use, short string, fn func(dc *devcluster.Cluster, cmd *cobra.Command, n int) error) *cobra.Command {
		return &cobra.Command{Use: use + " NODE", Short: short, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			n, err := devcluster.ParseNode(args[0])
			if err != nil {
				return err
			}
			dc, err := newCluster()
			if err != nil {
				return err
			}
			defer dc.Close()
			return fn(dc, cmd, n)
		}}
	}
	kill := nodeCmd("kill", "Hard-stop a node (simulate machine loss)", func(dc *devcluster.Cluster, cmd *cobra.Command, n int) error { return dc.Kill(cmd.Context(), n) })
	start := nodeCmd("start", "Start a stopped node", func(dc *devcluster.Cluster, cmd *cobra.Command, n int) error { return dc.Start(cmd.Context(), n) })
	pause := nodeCmd("pause", "Freeze a node (gray failure)", func(dc *devcluster.Cluster, cmd *cobra.Command, n int) error { return dc.Pause(cmd.Context(), n) })
	unpause := nodeCmd("unpause", "Unfreeze a node", func(dc *devcluster.Cluster, cmd *cobra.Command, n int) error { return dc.Unpause(cmd.Context(), n) })
	sshc := &cobra.Command{Use: "ssh NODE", Short: "Open a shell inside a node", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, err := devcluster.ParseNode(args[0])
		if err != nil {
			return err
		}
		p := exec.Command("docker", devcluster.SSHArgs(n)...)
		p.Stdin, p.Stdout, p.Stderr = os.Stdin, os.Stdout, os.Stderr
		return p.Run()
	}}
	addNode := &cobra.Command{Use: "add-node", Short: "Add another node", RunE: func(cmd *cobra.Command, _ []string) error {
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		n, err := dc.AddNode(cmd.Context())
		if err != nil {
			return err
		}
		fmt.Printf("added %s (%s)\n", n.Name, n.IP)
		return nil
	}}
	partition := &cobra.Command{Use: "partition A B", Short: "Drop traffic between two nodes (e.g. 1 3)", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		a, err := devcluster.ParseNode(args[0])
		if err != nil {
			return err
		}
		b, err := devcluster.ParseNode(args[1])
		if err != nil {
			return err
		}
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		return dc.Partition(cmd.Context(), a, b)
	}}
	heal := &cobra.Command{Use: "heal", Short: "Remove all partitions and latency", RunE: func(cmd *cobra.Command, _ []string) error {
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		return dc.Heal(cmd.Context())
	}}
	latency := &cobra.Command{Use: "latency NODE DURATION", Short: "Add network latency to a node (0 clears)", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		n, err := devcluster.ParseNode(args[0])
		if err != nil {
			return err
		}
		d, err := time.ParseDuration(args[1])
		if err != nil {
			return err
		}
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		return dc.Latency(cmd.Context(), n, d)
	}}
	status := &cobra.Command{Use: "status", Short: "Show dev containers", RunE: func(cmd *cobra.Command, _ []string) error {
		dc, err := newCluster()
		if err != nil {
			return err
		}
		defer dc.Close()
		ns, err := dc.Nodes(cmd.Context())
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NODE\tCONTAINER\tIP\tSTATE")
		for _, n := range ns {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", n.Name, n.Container, n.IP, n.State)
		}
		return tw.Flush()
	}}
	c.AddCommand(up, down, addNode, sshc, kill, start, pause, unpause, partition, heal, latency, status, devTrustCmd(newCluster), devTunnelCmd(), devPushCmd())
	return c
}

// findRepoDir walks up from the cwd looking for deploy/dev/Dockerfile.node.
func findRepoDir() string {
	dir, _ := os.Getwd()
	for d := dir; d != "/" && d != "."; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "deploy", "dev", "Dockerfile.node")); err == nil {
			return d
		}
	}
	return dir
}

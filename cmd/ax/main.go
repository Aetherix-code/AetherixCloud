// Command ax is the AetherixCloud CLI. It talks to any node's API over HTTPS
// with an API token (Connect-RPC), and can bootstrap machines over SSH.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var version = "dev"

type globalFlags struct {
	context string
}

var gf globalFlags

func main() {
	root := &cobra.Command{Use: "ax", Short: "AetherixCloud CLI", SilenceUsage: true, SilenceErrors: true, Version: version}
	root.PersistentFlags().StringVar(&gf.context, "context", "", "cluster context to use (default: current)")
	root.AddCommand(machineCmd(), clusterCmd(), contextCmd(), deployCmd(), psCmd(), logsCmd(), execCmd(), scaleCmd(), statusCmd(), devCmd(), projectCmd(), mcpCmd())
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

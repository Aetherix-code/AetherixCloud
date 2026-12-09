package main

import (
	"fmt"
	"os"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/spf13/cobra"
)

func clusterCmd() *cobra.Command {
	c := &cobra.Command{Use: "cluster", Short: "Cluster-wide backup and restore"}
	c.AddCommand(clusterBackupCmd(), clusterRestoreCmd())
	return c
}

func clusterBackupCmd() *cobra.Command {
	var out string
	c := &cobra.Command{
		Use:   "backup",
		Short: "Download a full store snapshot (.snapshot)",
		Long: `Streams ClusterService.Backup to a file (default: aetherix-YYYY-MM-DD.snapshot).

The snapshot includes every replicated store table and (version 2) the cluster
CA + cluster key so a node can be rebuilt with aetherixd init --from-backup.
Local Docker volume data is not included.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, err := newClients()
			if err != nil {
				return err
			}
			if out == "" {
				out = fmt.Sprintf("aetherix-%s.snapshot", time.Now().UTC().Format("2006-01-02"))
			}
			st, err := cl.Cluster.Backup(cmd.Context(), connect.NewRequest(&v1.BackupRequest{}))
			if err != nil {
				return err
			}
			f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return err
			}
			defer f.Close()
			n := 0
			for st.Receive() {
				b := st.Msg().Data
				if _, err := f.Write(b); err != nil {
					return err
				}
				n += len(b)
			}
			if err := st.Err(); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "wrote %s (%d bytes)\n", out, n)
			return nil
		},
	}
	c.Flags().StringVarP(&out, "output", "o", "", "output file (default aetherix-YYYY-MM-DD.snapshot)")
	return c
}

func clusterRestoreCmd() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:   "restore FILE",
		Short: "Restore cluster state from a .snapshot file",
		Long: `Uploads a snapshot via ClusterService.Restore.

Safety: refused unless the target is a freshly initialised single-node cluster
(no projects/services, ≤1 machine). Pass --force to override — this destroys
current cluster state. Peer machines and replicas are cleared; rejoin machines
afterwards and restore volumes from S3 if needed.

For total loss, prefer: aetherixd init --from-backup FILE (recovers identity too).`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			cl, err := newClients()
			if err != nil {
				return err
			}
			stream := cl.Cluster.Restore(cmd.Context())
			const chunk = 64 << 10
			send := func(data []byte, forceFlag bool) error {
				return stream.Send(&v1.RestoreChunk{Data: data, Force: forceFlag})
			}
			if len(raw) == 0 {
				if err := send(nil, force); err != nil {
					return err
				}
			} else {
				for i := 0; i < len(raw); i += chunk {
					end := i + chunk
					if end > len(raw) {
						end = len(raw)
					}
					if err := send(raw[i:end], force && i == 0); err != nil {
						return err
					}
				}
			}
			resp, err := stream.CloseAndReceive()
			if err != nil {
				return err
			}
			fmt.Printf("restored %d tables, %d rows; removed %d machines, cleared %d replicas\n",
				resp.Msg.Tables, resp.Msg.Rows, resp.Msg.MachinesRemoved, resp.Msg.ReplicasCleared)
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "destroy current cluster state even if not fresh")
	return c
}

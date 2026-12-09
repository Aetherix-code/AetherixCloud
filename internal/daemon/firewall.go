package daemon

import (
	"log/slog"
	"os/exec"
	"runtime"
)

// protectMeshPorts keeps service containers out of the node's control plane.
// The mesh/loopback API (8080) and Corrosion gossip (8787) are trusted-node
// surfaces; Docker bridge traffic must never reach them. Rules are idempotent
// and best-effort (iptables may be absent or the host may use another filter).
func protectMeshPorts(log *slog.Logger) {
	if runtime.GOOS != "linux" {
		return
	}
	ipt, err := exec.LookPath("iptables")
	if err != nil {
		log.Debug("iptables not found; skipping container/mesh isolation rules")
		return
	}
	for _, iface := range []string{"br-+", "docker0"} {
		for _, port := range []string{"8080", "8787"} {
			args := []string{"-C", "INPUT", "-i", iface, "-p", "tcp", "--dport", port, "-j", "DROP"}
			if exec.Command(ipt, args...).Run() == nil {
				continue
			}
			insert := []string{"-I", "INPUT", "-i", iface, "-p", "tcp", "--dport", port, "-j", "DROP"}
			if out, err := exec.Command(ipt, insert...).CombinedOutput(); err != nil {
				log.Debug("add container/mesh isolation rule", "iface", iface, "port", port, "err", err, "out", string(out))
			}
		}
	}
}

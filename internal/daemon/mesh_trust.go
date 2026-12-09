package daemon

import (
	"net"
	"net/http"

	"github.com/aetherix/aetherixcloud/internal/store"
)

// trustMesh restricts the unauthenticated node-to-node listener to loopback
// and the registered WireGuard addresses of cluster machines. Docker bridge
// traffic (containers) must never reach the node's admin surface.
func trustMesh(next http.Handler, st store.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := remoteIP(r.RemoteAddr)
		if ip == nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if ip.IsLoopback() {
			next.ServeHTTP(w, r)
			return
		}
		ms, err := store.ListMachines(r.Context(), st)
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		for _, m := range ms {
			if m.MeshIp != "" && net.ParseIP(m.MeshIp).Equal(ip) {
				next.ServeHTTP(w, r)
				return
			}
		}
		http.Error(w, "forbidden", http.StatusForbidden)
	})
}

func remoteIP(addr string) net.IP {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	return net.ParseIP(host)
}

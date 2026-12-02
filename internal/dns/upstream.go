package dns

import (
	"net"
	"strings"

	mdns "github.com/miekg/dns"
)

// defaultUpstreams used when resolv.conf has no usable recursive resolvers
// (common once this server is the only nameserver on the host).
var defaultUpstreams = []string{"1.1.1.1:53", "8.8.8.8:53"}

func (s *Server) upstreams() []string {
	var candidates []string
	if len(s.Upstream) > 0 {
		candidates = append(candidates, s.Upstream...)
	} else if cfg, err := mdns.ClientConfigFromFile("/etc/resolv.conf"); err == nil {
		for _, sv := range cfg.Servers {
			candidates = append(candidates, net.JoinHostPort(sv, cfg.Port))
		}
	}
	exclude := map[string]bool{}
	for _, e := range s.Exclude {
		if host, _, err := net.SplitHostPort(e); err == nil {
			exclude[host] = true
		} else {
			exclude[e] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, addr := range candidates {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			host, port = addr, "53"
		}
		host = strings.Trim(host, "[]")
		if exclude[host] || !usableUpstream(host) || seen[host] {
			continue
		}
		seen[host] = true
		out = append(out, net.JoinHostPort(host, port))
	}
	if len(out) == 0 {
		return append([]string(nil), defaultUpstreams...)
	}
	return out
}

// usableUpstream rejects loopback and link-local resolvers. Those usually
// point back at this process or Docker's stub and break SRV/recursion for
// external names (e.g. mongodb+srv:// Atlas lookups).
func usableUpstream(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return host != ""
	}
	return !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsUnspecified()
}

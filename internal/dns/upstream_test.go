package dns

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsableUpstream(t *testing.T) {
	require.False(t, usableUpstream("127.0.0.1"))
	require.False(t, usableUpstream("127.0.0.53"))
	require.False(t, usableUpstream("::1"))
	require.False(t, usableUpstream("0.0.0.0"))
	require.False(t, usableUpstream("169.254.1.1"))
	require.True(t, usableUpstream("1.1.1.1"))
	require.True(t, usableUpstream("8.8.8.8"))
	require.True(t, usableUpstream("10.0.0.53")) // private recursive DNS is OK
	require.True(t, usableUpstream("dns.example.com"))
}

func TestUpstreamsExcludeSelfAndLoopback(t *testing.T) {
	s := &Server{
		Upstream: []string{"127.0.0.53:53", "10.210.1.1:53", "1.1.1.1:53"},
		Exclude:  []string{"10.210.1.1"},
	}
	require.Equal(t, []string{"1.1.1.1:53"}, s.upstreams())
}

func TestUpstreamsFallbackWhenEmpty(t *testing.T) {
	s := &Server{Upstream: []string{"127.0.0.11:53"}, Exclude: []string{"10.210.1.1"}}
	require.Equal(t, defaultUpstreams, s.upstreams())
}

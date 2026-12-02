package runtime

import (
	"errors"
	"testing"
)

func TestFormatDockerSize(t *testing.T) {
	cases := map[int64]string{
		0:              "0B",
		512:            "512B",
		1024:           "1K",
		10 << 20:       "10M",
		10 << 30:       "10G",
		1 << 40:        "1T",
		(10 << 30) + 1: "10737418241B",
	}
	for n, want := range cases {
		if got := formatDockerSize(n); got != want {
			t.Errorf("formatDockerSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestIsQuotaUnsupported(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"Error response from daemon: create ax-vol: quota size requested but no quota support", true},
		{"create foo: no quota support", true},
		{"volume already exists", false},
		{"", false},
	}
	for _, c := range cases {
		var err error
		if c.msg != "" {
			err = errors.New(c.msg)
		}
		if got := isQuotaUnsupported(err); got != c.want {
			t.Errorf("isQuotaUnsupported(%q) = %v, want %v", c.msg, got, c.want)
		}
	}
}

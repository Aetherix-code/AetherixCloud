package build

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestResolveImageRetain(t *testing.T) {
	st := store.NewMemory()
	retain, err := ResolveImageRetain(t.Context(), st, 0)
	require.NoError(t, err)
	require.Equal(t, DefaultImageRetain, retain)

	require.NoError(t, PutImageRetainConfig(t.Context(), st, ImageRetainConfig{Retain: 3}))
	retain, err = ResolveImageRetain(t.Context(), st, 0)
	require.NoError(t, err)
	require.Equal(t, 3, retain)

	retain, err = ResolveImageRetain(t.Context(), st, 9)
	require.NoError(t, err)
	require.Equal(t, 9, retain)
}

func TestPruneUnusedImages(t *testing.T) {
	w, st := newWorker(t, &fakeBK{}, fakeSource{}, nil)
	require.NoError(t, PutImageRetainConfig(t.Context(), st, ImageRetainConfig{Retain: 2}))
	svc := putSvc(t, st)
	svc.Spec.Image = "127.0.0.1:5000/proj/web:keep-me"
	require.NoError(t, store.PutService(t.Context(), st, svc))

	listed := strings.Join([]string{
		"127.0.0.1:5000/proj/web:old-a",
		"127.0.0.1:5000/proj/web:old-b",
		"127.0.0.1:5000/proj/web:keep-me",
		"127.0.0.1:5000/proj/gone:x",
		"127.0.0.1:5000/ax-cache/proj/web:buildcache",
		"nginx:latest",
	}, "\n")
	rr := &fakeRunner{fn: func(c Cmd, out io.Writer) error {
		if c.Args[0] == "images" {
			_, _ = io.WriteString(out, listed+"\n")
		}
		return nil
	}}
	w.Pipeline.Runner = rr

	var log bytes.Buffer
	res := w.PruneUnusedImages(t.Context(), &log)
	require.Empty(t, res.Error, log.String())
	require.Equal(t, 2, res.Kept) // keep-me + one extra (retain=2)
	require.Contains(t, res.Removed, "127.0.0.1:5000/proj/gone:x")
	require.Contains(t, res.Removed, "127.0.0.1:5000/proj/web:old-a")
	require.NotContains(t, res.Removed, "127.0.0.1:5000/proj/web:keep-me")
	require.NotContains(t, res.Removed, "127.0.0.1:5000/ax-cache/proj/web:buildcache")

	var rmi []string
	var pruned bool
	for _, c := range rr.cmds {
		switch {
		case len(c.Args) >= 2 && c.Args[0] == "rmi":
			rmi = append(rmi, c.Args[len(c.Args)-1])
		case len(c.Args) >= 2 && c.Args[0] == "image" && c.Args[1] == "prune":
			pruned = true
		}
	}
	require.True(t, pruned)
	require.Contains(t, rmi, "127.0.0.1:5000/proj/gone:x")
	require.Contains(t, rmi, "127.0.0.1:5000/proj/web:old-a")
}

func TestImagesPruneAPI(t *testing.T) {
	_, srv, st, w := newAPI(t)
	require.NoError(t, PutImageRetainConfig(t.Context(), st, ImageRetainConfig{Retain: 1}))
	svc := putSvc(t, st)
	svc.Spec.Image = "127.0.0.1:5000/proj/web:live"
	require.NoError(t, store.PutService(t.Context(), st, svc))
	rr := &fakeRunner{fn: func(c Cmd, out io.Writer) error {
		if c.Args[0] == "images" {
			_, _ = io.WriteString(out, "127.0.0.1:5000/proj/web:live\n127.0.0.1:5000/proj/web:stale\n")
		}
		return nil
	}}
	w.Pipeline.Runner = rr

	resp, err := http.Post(srv.URL+ImagesPrunePath, "application/json", nil)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	require.Contains(t, string(body), `"machine_id":"m1"`)
	require.Contains(t, string(body), "proj/web:stale")
}

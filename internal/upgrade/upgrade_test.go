package upgrade

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestNormalizeEqual(t *testing.T) {
	require.Equal(t, "v0.4.0", Normalize("0.4.0"))
	require.Equal(t, "v0.4.0", Normalize("v0.4.0"))
	require.Equal(t, "dev", Normalize("dev"))
	require.True(t, Equal("v0.4.0", "0.4.0"))
	require.False(t, Equal("v0.4.0", "v0.4.1"))
	require.Equal(t, "aetherixcloud_0.4.0_linux_amd64.tar.gz", ArchiveName("v0.4.0", "amd64"))
}

func TestCheckLatestForceBypassesCache(t *testing.T) {
	latestMu.Lock()
	latestCache = struct {
		at      time.Time
		repo    string
		channel string
		rel     Release
	}{}
	latestMu.Unlock()

	var hits int
	tag := "v0.3.7"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example/tag","body":"","published_at":"2026-01-01T00:00:00Z"}`, tag)
	}))
	defer srv.Close()

	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		// Redirect GitHub Releases URL to the test server without parsing URLs.
		req, err := http.NewRequestWithContext(r.Context(), r.Method, srv.URL, nil)
		if err != nil {
			return nil, err
		}
		for k, vs := range r.Header {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		return srv.Client().Do(req)
	})}

	rel, err := CheckLatest(context.Background(), "Aetherix-code/AetherixCloud", "latest", hc, false)
	require.NoError(t, err)
	require.Equal(t, "v0.3.7", rel.Tag)
	require.Equal(t, 1, hits)

	rel, err = CheckLatest(context.Background(), "Aetherix-code/AetherixCloud", "latest", hc, false)
	require.NoError(t, err)
	require.Equal(t, "v0.3.7", rel.Tag)
	require.Equal(t, 1, hits, "cached lookup should not hit network")

	tag = "v0.3.8"
	rel, err = CheckLatest(context.Background(), "Aetherix-code/AetherixCloud", "latest", hc, true)
	require.NoError(t, err)
	require.Equal(t, "v0.3.8", rel.Tag)
	require.Equal(t, 2, hits, "force should bypass cache")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConfigTargets(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, PutConfig(ctx, st, Config{DesiredVersion: "v1.0.0", MachineIDs: []string{"m2"}}))
	cfg, err := GetConfig(ctx, st)
	require.NoError(t, err)
	require.False(t, cfg.Targets("m1"))
	require.True(t, cfg.Targets("m2"))
	cfg.MachineIDs = nil
	require.True(t, cfg.Targets("m1"))
}

func TestMaybeCompleteClearsWhenTargetsDone(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m1", Name: "a", AgentVersion: "v0.3.6"}))
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m2", Name: "b", AgentVersion: "v0.3.5"}))
	require.NoError(t, PutConfig(ctx, st, Config{DesiredVersion: "v0.3.6", MachineIDs: []string{"m1"}}))

	cfg, err := GetConfig(ctx, st)
	require.NoError(t, err)
	cfg, cleared, err := MaybeComplete(ctx, st, cfg)
	require.NoError(t, err)
	require.True(t, cleared)
	require.Empty(t, cfg.DesiredVersion)

	// Incomplete target stays.
	require.NoError(t, PutConfig(ctx, st, Config{DesiredVersion: "v0.3.6"}))
	cfg, err = GetConfig(ctx, st)
	require.NoError(t, err)
	_, cleared, err = MaybeComplete(ctx, st, cfg)
	require.NoError(t, err)
	require.False(t, cleared)

	// In-progress status blocks completion even when versions match.
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m2", Name: "b", AgentVersion: "v0.3.6", UpgradeStatus: "downloading"}))
	cfg, err = GetConfig(ctx, st)
	require.NoError(t, err)
	_, cleared, err = MaybeComplete(ctx, st, cfg)
	require.NoError(t, err)
	require.False(t, cleared)
}

func TestStatusPayloadListsAllMachines(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m1", Name: "a", AgentVersion: "v0.3.5"}))
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m2", Name: "b", AgentVersion: "v0.3.6"}))
	// MachineIDs targets only m1 for apply — UI still lists both.
	cfg := Config{DesiredVersion: "v0.3.6", MachineIDs: []string{"m1"}}
	rows, onTarget, total, err := StatusPayload(ctx, st, cfg)
	require.NoError(t, err)
	require.Equal(t, int32(2), total)
	require.Equal(t, int32(1), onTarget)
	require.Len(t, rows, 2)
	by := map[string]*v1.MachineUpgrade{}
	for _, r := range rows {
		by[r.MachineId] = r
	}
	require.False(t, by["m1"].OnTarget)
	require.True(t, by["m2"].OnTarget)
}

func TestApplyInstallsBinaries(t *testing.T) {
	dir := t.TempDir()
	payload := buildReleaseTar(t, dir)
	sum := sha256.Sum256(payload)
	archive := "aetherixcloud_1.2.3_linux_amd64.tar.gz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/"+archive:
			_, _ = w.Write(payload)
		case r.URL.Path == "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	binDir := t.TempDir()
	require.NoError(t, Apply(context.Background(), ApplyOptions{
		Version:      "v1.2.3",
		Arch:         "amd64",
		DownloadBase: srv.URL,
		BinDir:       binDir,
		SkipRestart:  true,
		SkipHostDeps: true,
		HTTPClient:   srv.Client(),
	}))
	require.FileExists(t, filepath.Join(binDir, "aetherixd"))
	require.FileExists(t, filepath.Join(binDir, "ax"))
}

func TestWatcherAppliesDesired(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m1", Name: "n1", AgentVersion: "v0.1.0"}))
	require.NoError(t, PutConfig(ctx, st, Config{DesiredVersion: "v0.2.0"}))

	applied := make(chan ApplyOptions, 8)
	w := &Watcher{
		Store: st, Self: "m1", Version: "v0.1.0", Arch: "amd64",
		interval: 10 * time.Millisecond,
		Apply: func(_ context.Context, opt ApplyOptions) error {
			applied <- opt
			return ErrPendingRestart
		},
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _ = w.Run(runCtx) }()

	select {
	case opt := <-applied:
		require.Equal(t, "v0.2.0", Normalize(opt.Version))
	case <-time.After(2 * time.Second):
		t.Fatal("upgrade not applied")
	}
	require.Eventually(t, func() bool {
		m, err := store.GetMachine(ctx, st, "m1")
		return err == nil && m.UpgradeStatus == "pending_restart"
	}, 2*time.Second, 20*time.Millisecond)

	// Must not re-enter Apply while waiting for restart (loop regression).
	time.Sleep(80 * time.Millisecond)
	require.Empty(t, applied)
}

func buildReleaseTar(t *testing.T, dir string) []byte {
	t.Helper()
	path := filepath.Join(dir, "rel.tgz")
	f, err := os.Create(path)
	require.NoError(t, err)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"aetherixd", "ax"} {
		body := []byte("#!/bin/sh\necho " + name + "\n")
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}))
		_, err = tw.Write(body)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	require.NoError(t, f.Close())
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return b
}

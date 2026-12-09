package logstore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAppendReplayAndSearch(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	require.NoError(t, err)

	t0 := time.Unix(1_700_000_000, 0)
	a := Meta{ServiceID: "svc_web", DeploymentID: "dep_2", ReplicaID: "rep_a", MachineID: "m1"}
	b := Meta{ServiceID: "svc_web", DeploymentID: "dep_2", ReplicaID: "rep_b", MachineID: "m2"}
	require.NoError(t, st.AppendBatch(a, []Entry{
		{Time: t0, Meta: a, Stream: "stdout", Line: "listening on :3000"},
		{Time: t0.Add(2 * time.Second), Meta: a, Stream: "stdout", Line: "GET /healthz 200"},
		{Time: t0.Add(4 * time.Second), Meta: a, Stream: "stderr", Line: "warning: cache miss"},
	}))
	require.NoError(t, st.AppendBatch(b, []Entry{
		{Time: t0.Add(time.Second), Meta: b, Stream: "stdout", Line: "connected to postgres"},
		{Time: t0.Add(3 * time.Second), Meta: b, Stream: "stdout", Line: "GET /api/orders 200"},
	}))

	last, ok, err := st.LastTime(a)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, t0.Add(4*time.Second), last)

	var replayed []Entry
	require.NoError(t, st.Replay(Filter{ServiceID: "svc_web", DeploymentID: "dep_2"}, 3, func(e Entry) error {
		replayed = append(replayed, e)
		return nil
	}))
	require.Len(t, replayed, 3)
	require.Equal(t, "GET /healthz 200", replayed[0].Line)
	require.Equal(t, "warning: cache miss", replayed[2].Line)
	require.Equal(t, "m1", replayed[0].MachineID)

	var filtered []Entry
	require.NoError(t, st.Replay(Filter{ServiceID: "svc_web", Query: "GET"}, 10, func(e Entry) error {
		filtered = append(filtered, e)
		return nil
	}))
	require.Len(t, filtered, 2)
	require.Equal(t, "GET /healthz 200", filtered[0].Line)

	matches, truncated, err := st.Search(Filter{ServiceID: "svc_web", Query: "200"}, 1)
	require.NoError(t, err)
	require.True(t, truncated)
	require.Len(t, matches, 1)
	require.Equal(t, "GET /api/orders 200", matches[0].Line, "search returns newest first")
}

func TestReplaySinceAndReplicas(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	t0 := time.Unix(1_700_000_000, 0)
	for _, rep := range []string{"a", "b"} {
		m := Meta{ServiceID: "svc", DeploymentID: "dep", ReplicaID: rep, MachineID: "m"}
		require.NoError(t, st.AppendBatch(m, []Entry{
			{Time: t0, Meta: m, Stream: "stdout", Line: "old " + rep},
			{Time: t0.Add(10 * time.Second), Meta: m, Stream: "stdout", Line: "new " + rep},
		}))
	}
	var got []Entry
	require.NoError(t, st.Replay(Filter{ServiceID: "svc", DeploymentID: "dep", ReplicaID: "b", Since: t0.Add(time.Second)}, 10, func(e Entry) error {
		got = append(got, e)
		return nil
	}))
	require.Len(t, got, 1)
	require.Equal(t, "new b", got[0].Line)
}

func TestPruneRetentionAndActive(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	now := time.Now()
	old := now.Add(-31 * 24 * time.Hour)
	for _, rep := range []string{"old", "active"} {
		m := Meta{ServiceID: "svc", DeploymentID: "dep", ReplicaID: rep, MachineID: "m"}
		require.NoError(t, st.AppendBatch(m, []Entry{{Time: old, Meta: m, Stream: "stdout", Line: "x"}}))
		path := filepath.Join(dir, "svc", "dep", rep+".log")
		_, err := os.Stat(path)
		require.NoError(t, err)
		require.NoError(t, os.Chtimes(path, old, old))
	}
	require.NoError(t, st.Prune(30*24*time.Hour, map[string]bool{"active": true}, now))
	require.Equal(t, 1, st.Count())
	_, err := os.Stat(filepath.Join(dir, "svc", "dep", "old.log"))
	require.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(dir, "svc", "dep", "active.log"))
	require.NoError(t, err)
}

func TestServiceRequired(t *testing.T) {
	st, _ := Open(t.TempDir())
	_, _, err := st.Search(Filter{}, 10)
	require.ErrorContains(t, err, "service_id")
}

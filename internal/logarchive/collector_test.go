package logarchive

import (
	"context"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/logstore"
	"github.com/aetherix/aetherixcloud/internal/runtime"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestArchiveReplica(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	rt := runtime.NewFake()
	rt.Images["img"] = true
	cid, err := rt.CreateContainer(ctx, runtime.ContainerSpec{Image: "img", Name: "web-1",
		Labels: map[string]string{runtime.LabelManaged: "true", runtime.LabelMachine: "m1"}})
	require.NoError(t, err)
	require.NoError(t, rt.StartContainer(ctx, cid))
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "rep1", ServiceId: "svc1", DeploymentId: "dep1",
		MachineId: "m1", ContainerId: cid, DesiredRunning: true, State: v1.ReplicaState_REPLICA_STATE_RUNNING}))

	root := t.TempDir()
	logs, err := logstore.Open(root)
	require.NoError(t, err)
	c := &Collector{Logs: logs, Store: st, Runtime: rt, Self: "m1", Retention: time.Hour}
	require.NoError(t, c.ArchiveReplica(ctx, &v1.Replica{Id: "rep1", ServiceId: "svc1", DeploymentId: "dep1",
		MachineId: "m1", ContainerId: cid}))

	last, ok, err := logs.LastTime(logstore.Meta{ServiceID: "svc1", DeploymentID: "dep1", ReplicaID: "rep1"})
	require.NoError(t, err)
	require.True(t, ok)
	require.WithinDuration(t, time.Now(), last, time.Minute)

	var entries []logstore.Entry
	require.NoError(t, logs.Replay(logstore.Filter{ServiceID: "svc1", DeploymentID: "dep1"}, 10, func(e logstore.Entry) error {
		entries = append(entries, e)
		return nil
	}))
	require.Len(t, entries, 1)
	require.Equal(t, "fake log", entries[0].Line)
	require.Equal(t, "m1", entries[0].MachineID)
}

func TestRetentionFromEnv(t *testing.T) {
	t.Setenv("AX_LOG_RETENTION_DAYS", "7")
	require.Equal(t, 7*24*time.Hour, RetentionFromEnv())
	t.Setenv("AX_LOG_RETENTION_DAYS", "0")
	require.Equal(t, 30*24*time.Hour, RetentionFromEnv())
	t.Setenv("AX_LOG_RETENTION_DAYS", "9999")
	require.Equal(t, 365*24*time.Hour, RetentionFromEnv())
}

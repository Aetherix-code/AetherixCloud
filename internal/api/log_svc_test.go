package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/gen/aetherix/v1/aetherixv1connect"
	"github.com/aetherix/aetherixcloud/internal/logstore"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func logAPI(t *testing.T) (aetherixv1connect.LogServiceClient, *logstore.Store) {
	t.Helper()
	logs, err := logstore.Open(t.TempDir())
	require.NoError(t, err)
	meta := logstore.Meta{ServiceID: "svc1", DeploymentID: "dep1", ReplicaID: "rep1", MachineID: "m1"}
	meta2 := logstore.Meta{ServiceID: "svc1", DeploymentID: "dep0", ReplicaID: "rep0", MachineID: "m1"}
	t0 := time.Unix(1_700_000_000, 0)
	require.NoError(t, logs.AppendBatch(meta, []logstore.Entry{
		{Time: t0, Meta: meta, Stream: "stdout", Line: "hello world"},
		{Time: t0.Add(time.Second), Meta: meta, Stream: "stderr", Line: "boom"},
	}))
	require.NoError(t, logs.AppendBatch(meta2, []logstore.Entry{
		{Time: t0.Add(-time.Second), Meta: meta2, Stream: "stdout", Line: "old deployment"},
	}))
	ts := httptest.NewServer(Handler(Deps{Store: store.NewMemory(), Logs: logs}))
	t.Cleanup(ts.Close)
	return aetherixv1connect.NewLogServiceClient(ts.Client(), ts.URL), logs
}

func TestSearchLogsAndHistoricalReplay(t *testing.T) {
	client, _ := logAPI(t)
	ctx := context.Background()

	res, err := client.SearchLogs(ctx, connect.NewRequest(&v1.SearchLogsRequest{ServiceId: "svc1", Query: "hello"}))
	require.NoError(t, err)
	require.Len(t, res.Msg.Entries, 1)
	require.Equal(t, "hello world", res.Msg.Entries[0].Line)
	require.Equal(t, "dep1", res.Msg.Entries[0].DeploymentId)

	res, err = client.SearchLogs(ctx, connect.NewRequest(&v1.SearchLogsRequest{ServiceId: "svc1", Query: "o", Limit: 1}))
	require.NoError(t, err)
	require.Len(t, res.Msg.Entries, 1)
	require.True(t, res.Msg.Truncated)
	require.Equal(t, "boom", res.Msg.Entries[0].Line, "newest match first")

	stream, err := client.StreamLogs(ctx, connect.NewRequest(&v1.StreamLogsRequest{ServiceId: "svc1", DeploymentId: "dep1", Follow: false, Tail: 10}))
	require.NoError(t, err)
	var lines []string
	for stream.Receive() {
		lines = append(lines, stream.Msg().Line)
	}
	require.NoError(t, stream.Err())
	require.Equal(t, []string{"hello world", "boom"}, lines)
}

func TestSearchLogsRequiresService(t *testing.T) {
	client, _ := logAPI(t)
	_, err := client.SearchLogs(context.Background(), connect.NewRequest(&v1.SearchLogsRequest{Query: "x"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestSearchLogsMergesPeerArchive(t *testing.T) {
	peerLogs, err := logstore.Open(t.TempDir())
	require.NoError(t, err)
	pm := logstore.Meta{ServiceID: "svc1", DeploymentID: "dep1", ReplicaID: "rep2", MachineID: "m2"}
	require.NoError(t, peerLogs.AppendBatch(pm, []logstore.Entry{{Time: time.Unix(1_700_000_010, 0), Meta: pm, Stream: "stdout", Line: "peer match"}}))
	peerTS := httptest.NewUnstartedServer(Handler(Deps{Store: store.NewMemory(), Logs: peerLogs}))
	peerTS.EnableHTTP2 = true
	peerTS.StartTLS()
	defer peerTS.Close()

	localLogs, err := logstore.Open(t.TempDir())
	require.NoError(t, err)
	lm := logstore.Meta{ServiceID: "svc1", DeploymentID: "dep1", ReplicaID: "rep1", MachineID: "m1"}
	require.NoError(t, localLogs.AppendBatch(lm, []logstore.Entry{{Time: time.Unix(1_700_000_020, 0), Meta: lm, Stream: "stdout", Line: "local match"}}))
	mainStore := store.NewMemory()
	require.NoError(t, store.PutMachine(context.Background(), mainStore, &v1.Machine{Id: "m2", MeshIp: "10.0.0.2", State: v1.MachineState_MACHINE_STATE_UP}))
	mainTS := httptest.NewServer(Handler(Deps{Store: mainStore, Logs: localLogs, HTTPClient: peerTS.Client(), PeerURL: func(string) string { return peerTS.URL }}))
	defer mainTS.Close()

	client := aetherixv1connect.NewLogServiceClient(mainTS.Client(), mainTS.URL)
	res, err := client.SearchLogs(context.Background(), connect.NewRequest(&v1.SearchLogsRequest{ServiceId: "svc1", Query: "match"}))
	require.NoError(t, err)
	require.Len(t, res.Msg.Entries, 2)
	require.Equal(t, "local match", res.Msg.Entries[0].Line, "newest first")
	require.Equal(t, "m2", res.Msg.Entries[1].MachineId)
}

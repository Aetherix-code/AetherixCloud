package metrics_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/metrics"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestBuildOverview(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	views := []metrics.SeriesView{
		{
			Meta: metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
			Samples: []metrics.Sample{
				{Time: t0, CPUPercent: 10, MemoryUsage: 100, NetRxBytes: 1000, NetTxBytes: 500, BlockRead: 100, BlockWrite: 50},
				{Time: t0.Add(10 * time.Second), CPUPercent: 42, MemoryUsage: 300, NetRxBytes: 5000, NetTxBytes: 2500, BlockRead: 1100, BlockWrite: 250},
			},
		},
		{
			Meta:    metrics.Meta{ServiceID: "svc_a", ReplicaID: "r2", MachineID: "m2"},
			Samples: []metrics.Sample{{Time: t0.Add(5 * time.Second), CPUPercent: 8, MemoryUsage: 64}},
		},
		{
			// Newer duplicate of r1: the newest sample wins.
			Meta:    metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
			Samples: []metrics.Sample{{Time: t0.Add(20 * time.Second), CPUPercent: 55, MemoryUsage: 400, NetRxBytes: 5000, NetTxBytes: 2500}},
		},
		{
			// Untagged series (e.g. a stray buffer entry) are ignored.
			Meta:    metrics.Meta{ReplicaID: "orphan"},
			Samples: []metrics.Sample{{Time: t0, CPUPercent: 99}},
		},
	}

	out := metrics.BuildOverview(views)
	require.Len(t, out.Replicas, 2)
	require.Equal(t, []string{"r1", "r2"}, []string{out.Replicas[0].ReplicaID, out.Replicas[1].ReplicaID})

	r1 := out.Replicas[0]
	require.Equal(t, "svc_a", r1.ServiceID)
	require.Equal(t, "m1", r1.MachineID)
	require.InDelta(t, 55, r1.CPUPercent, 0.001)
	require.EqualValues(t, 400, r1.MemoryBytes)
	require.Equal(t, t0.Add(20*time.Second).UnixMilli(), r1.SampledAt)

	r2 := out.Replicas[1]
	require.InDelta(t, 8, r2.CPUPercent, 0.001)
	require.Zero(t, r2.NetRxBytesPerSec, "a single sample has no rate yet")
	require.Equal(t, t0.Add(20*time.Second).UnixMilli(), out.SampledAt)
}

func TestBuildOverviewRatesAndCounterReset(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	views := []metrics.SeriesView{{
		Meta: metrics.Meta{ServiceID: "svc", ReplicaID: "r1", MachineID: "m1"},
		Samples: []metrics.Sample{
			{Time: t0, NetRxBytes: 1000, NetTxBytes: 400, BlockRead: 100, BlockWrite: 10},
			{Time: t0.Add(10 * time.Second), NetRxBytes: 5000, NetTxBytes: 2400, BlockRead: 1100, BlockWrite: 210},
		},
	}}
	r := metrics.BuildOverview(views).Replicas[0]
	require.InDelta(t, 400, r.NetRxBytesPerSec, 0.001)
	require.InDelta(t, 200, r.NetTxBytesPerSec, 0.001)
	require.InDelta(t, 100, r.BlockReadBytesPerSec, 0.001)
	require.InDelta(t, 20, r.BlockWriteBytesPerSec, 0.001)

	// A restarted container resets cumulative counters; report zero, not a spike.
	views[0].Samples = []metrics.Sample{
		{Time: t0, NetRxBytes: 5000},
		{Time: t0.Add(10 * time.Second), NetRxBytes: 100},
	}
	r = metrics.BuildOverview(views).Replicas[0]
	require.Zero(t, r.NetRxBytesPerSec)
}

func TestOverviewHandlerMergesPeers(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "r1", ServiceId: "svc_a", MachineId: "m1"}))
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "r2", ServiceId: "svc_b", MachineId: "m2"}))

	t0 := time.Now()
	buf := metrics.NewBuffer(8, 8)
	buf.Record("r1", metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
		metrics.Sample{Time: t0, CPUPercent: 11, MemoryUsage: 1024, NetRxBytes: 10})
	buf.Record("r1", metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
		metrics.Sample{Time: t0.Add(10 * time.Second), CPUPercent: 22, MemoryUsage: 2048, NetRxBytes: 1010})

	var gotMachine, gotService string
	var gotLatest bool
	svcAPI := &metrics.API{
		Collector: &metrics.Collector{Buffer: buf},
		Store:     st,
		Self:      "m1",
		PeerFetch: func(_ context.Context, machineID, serviceID string, latest bool, _ time.Duration) ([]metrics.SeriesView, error) {
			gotMachine, gotService, gotLatest = machineID, serviceID, latest
			return []metrics.SeriesView{{
				Meta:    metrics.Meta{ServiceID: "svc_b", ReplicaID: "r2", MachineID: "m2"},
				Samples: []metrics.Sample{{Time: t0, CPUPercent: 5, MemoryUsage: 512}},
			}}, nil
		},
	}

	rec := httptest.NewRecorder()
	svcAPI.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/metrics?overview=1", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "m2", gotMachine)
	require.Empty(t, gotService)
	require.True(t, gotLatest)

	var out metrics.OverviewResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.Replicas, 2)
	require.Equal(t, "r1", out.Replicas[0].ReplicaID)
	require.InDelta(t, 22, out.Replicas[0].CPUPercent, 0.001)
	require.InDelta(t, 100, out.Replicas[0].NetRxBytesPerSec, 0.001)
	require.Equal(t, "r2", out.Replicas[1].ReplicaID)
}

func TestLatestSamplesAndLocalOnly(t *testing.T) {
	t0 := time.Now()
	buf := metrics.NewBuffer(8, 8)
	for i := 0; i < 5; i++ {
		buf.Record("r1", metrics.Meta{ServiceID: "svc", ReplicaID: "r1", MachineID: "m1"},
			metrics.Sample{Time: t0.Add(time.Duration(i) * time.Second), CPUPercent: float64(i)})
	}
	svcAPI := &metrics.API{
		Collector: &metrics.Collector{Buffer: buf},
		Store:     store.NewMemory(),
		Self:      "m1",
		PeerFetch: func(context.Context, string, string, bool, time.Duration) ([]metrics.SeriesView, error) {
			t.Fatal("local=1 must not fetch peers")
			return nil, nil
		},
	}

	rec := httptest.NewRecorder()
	svcAPI.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/metrics?service_id=svc&latest=1&local=1", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	var out metrics.Response
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.Series, 1)
	require.Len(t, out.Series[0].Samples, 2, "latest keeps only the two newest samples")
	require.Equal(t, 4.0, out.Series[0].Samples[1].CPUPercent)
}

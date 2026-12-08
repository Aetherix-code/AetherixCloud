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

func TestBuildProjects(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	views := []metrics.SeriesView{
		{
			Meta: metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
			Samples: []metrics.Sample{
				{Time: t0, CPUPercent: 10, MemoryUsage: 100},
				{Time: t0.Add(10 * time.Second), CPUPercent: 20, MemoryUsage: 200},
			},
		},
		{
			Meta: metrics.Meta{ServiceID: "svc_b", ReplicaID: "r2", MachineID: "m2"},
			Samples: []metrics.Sample{
				{Time: t0, CPUPercent: 5, MemoryUsage: 50},
				{Time: t0.Add(10 * time.Second), CPUPercent: 7, MemoryUsage: 70},
			},
		},
		{
			Meta: metrics.Meta{ServiceID: "svc_c", ReplicaID: "r3", MachineID: "m1"},
			Samples: []metrics.Sample{
				{Time: t0, CPUPercent: 3, MemoryUsage: 30},
				{Time: t0.Add(10 * time.Second), CPUPercent: 4, MemoryUsage: 40},
			},
		},
		{
			// A series for a service that no longer exists is ignored.
			Meta:    metrics.Meta{ServiceID: "ghost", ReplicaID: "r9"},
			Samples: []metrics.Sample{{Time: t0, CPUPercent: 99}},
		},
	}
	out := metrics.BuildProjects(map[string]string{"svc_a": "prj_1", "svc_b": "prj_1", "svc_c": "prj_2"}, views)
	require.Len(t, out.Projects, 2)
	require.Equal(t, "prj_1", out.Projects[0].ProjectID)
	require.InDelta(t, 27, out.Projects[0].CPUPercent, 0.001)
	require.EqualValues(t, 270, out.Projects[0].MemoryBytes)
	require.Equal(t, []float64{15, 27}, out.Projects[0].CPUHistory)
	require.Equal(t, []float64{150, 270}, out.Projects[0].MemoryHistory)
	require.Len(t, out.Projects[0].Times, 2)
	require.Equal(t, 2, out.Projects[0].Replicas)
	require.Equal(t, "prj_2", out.Projects[1].ProjectID)
	require.InDelta(t, 4, out.Projects[1].CPUPercent, 0.001)
	require.Equal(t, t0.Add(10*time.Second).UnixMilli(), out.SampledAt)

	require.Empty(t, metrics.BuildProjects(nil, nil).Projects)

	// A project with services but no samples yet still gets an (idle) entry.
	empty := metrics.BuildProjects(map[string]string{"svc_z": "prj_zero"}, nil)
	require.Len(t, empty.Projects, 1)
	require.Equal(t, "prj_zero", empty.Projects[0].ProjectID)
	require.Zero(t, empty.Projects[0].Replicas)
	require.Zero(t, empty.Projects[0].CPUPercent)
}

func TestProjectsHandlerMergesWindowedPeers(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutService(ctx, st, &v1.Service{Id: "svc_a", ProjectId: "prj_1", Name: "web"}))
	require.NoError(t, store.PutService(ctx, st, &v1.Service{Id: "svc_b", ProjectId: "prj_1", Name: "api"}))
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "r1", ServiceId: "svc_a", MachineId: "m1"}))
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "r2", ServiceId: "svc_b", MachineId: "m2"}))

	now := time.Now()
	buf := metrics.NewBuffer(16, 16)
	buf.Record("r1", metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
		metrics.Sample{Time: now.Add(-90 * time.Second), CPUPercent: 99, MemoryUsage: 999}) // outside window
	buf.Record("r1", metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
		metrics.Sample{Time: now.Add(-20 * time.Second), CPUPercent: 10, MemoryUsage: 100})
	buf.Record("r1", metrics.Meta{ServiceID: "svc_a", ReplicaID: "r1", MachineID: "m1"},
		metrics.Sample{Time: now.Add(-10 * time.Second), CPUPercent: 20, MemoryUsage: 200})

	var gotLatest bool
	var gotWindow time.Duration
	svcAPI := &metrics.API{
		Collector: &metrics.Collector{Buffer: buf},
		Store:     st,
		Self:      "m1",
		PeerFetch: func(_ context.Context, machineID, serviceID string, latest bool, window time.Duration) ([]metrics.SeriesView, error) {
			require.Equal(t, "m2", machineID)
			require.Empty(t, serviceID)
			gotLatest, gotWindow = latest, window
			return []metrics.SeriesView{{
				Meta: metrics.Meta{ServiceID: "svc_b", ReplicaID: "r2", MachineID: "m2"},
				Samples: []metrics.Sample{
					{Time: now.Add(-20 * time.Second), CPUPercent: 2, MemoryUsage: 20},
					{Time: now.Add(-10 * time.Second), CPUPercent: 4, MemoryUsage: 40},
				},
			}}, nil
		},
	}

	rec := httptest.NewRecorder()
	svcAPI.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/metrics?projects=1&window=60", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.False(t, gotLatest)
	require.Equal(t, 60*time.Second, gotWindow)

	var out metrics.ProjectsUsageResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.Projects, 1)
	p := out.Projects[0]
	require.Equal(t, "prj_1", p.ProjectID)
	require.Equal(t, 2, p.Replicas)
	require.InDelta(t, 24, p.CPUPercent, 0.001)
	require.EqualValues(t, 240, p.MemoryBytes)
	require.Len(t, p.CPUHistory, 2, "the 90s-old sample is outside the window")
}

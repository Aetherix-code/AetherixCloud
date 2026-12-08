package metrics

import (
	"context"
	"sort"
	"time"

	"github.com/aetherix/aetherixcloud/internal/store"
)

// ProjectUsage is current resource usage plus a short history for one project,
// aggregated across all of its replicas.
type ProjectUsage struct {
	ProjectID string `json:"project_id"`

	CPUPercent  float64 `json:"cpu_percent"`  // sum across replicas; 100 = one core
	MemoryBytes uint64  `json:"memory_bytes"` // sum across replicas

	CPUHistory    []float64 `json:"cpu_history"`
	MemoryHistory []float64 `json:"memory_history"`
	Times         []int64   `json:"times"` // unix millis, aligned with the histories

	Replicas  int   `json:"replicas"` // replicas contributing samples
	SampledAt int64 `json:"sampled_at,omitempty"`
}

// ProjectsUsageResponse is the body of GET /api/metrics?projects=1.
type ProjectsUsageResponse struct {
	Projects  []ProjectUsage `json:"projects"`
	SampledAt int64          `json:"sampled_at,omitempty"`
}

// Projects returns per-project current usage and a short history. It maps the
// visible series to projects through the service store, then merges peer data.
func (a *API) Projects(ctx context.Context, localOnly bool, window time.Duration) ProjectsUsageResponse {
	if a.Store == nil {
		return ProjectsUsageResponse{}
	}
	services, err := store.ListServices(ctx, a.Store, nil)
	if err != nil {
		return ProjectsUsageResponse{}
	}
	projectByService := make(map[string]string, len(services))
	for _, svc := range services {
		if svc.ProjectId != "" {
			projectByService[svc.Id] = svc.ProjectId
		}
	}
	views := []SeriesView{}
	if a.Collector != nil {
		views = a.Collector.Buffer.ForServiceSince("", time.Now().Add(-window))
	}
	views = append(views, a.peerViews(ctx, localOnly, "", false, window)...)
	return BuildProjects(projectByService, views)
}

// BuildProjects groups replica series by project and sums their CPU/memory at
// each point on the shared time axis. Projects with services but no samples yet
// are returned with zeroes so the dashboard can show an idle state.
func BuildProjects(projectByService map[string]string, views []SeriesView) ProjectsUsageResponse {
	projectIDs := map[string]bool{}
	byProject := map[string][]SeriesView{}
	for _, projectID := range projectByService {
		if projectID != "" {
			projectIDs[projectID] = true
		}
	}
	for _, v := range views {
		projectID := projectByService[v.Meta.ServiceID]
		if projectID == "" {
			continue
		}
		projectIDs[projectID] = true
		byProject[projectID] = append(byProject[projectID], v)
	}

	out := ProjectsUsageResponse{Projects: make([]ProjectUsage, 0, len(projectIDs))}
	for projectID := range projectIDs {
		agg := SumViews(byProject[projectID])
		n := len(agg.CPUPercent)
		if n == 0 {
			out.Projects = append(out.Projects, ProjectUsage{ProjectID: projectID})
			continue
		}
		usage := ProjectUsage{
			ProjectID:     projectID,
			CPUPercent:    agg.CPUPercent[n-1],
			MemoryBytes:   uint64(agg.MemoryUsage[n-1]),
			CPUHistory:    agg.CPUPercent,
			MemoryHistory: agg.MemoryUsage,
			Times:         agg.Times,
			Replicas:      sampledReplicas(byProject[projectID]),
			SampledAt:     agg.Times[n-1],
		}
		if usage.SampledAt > out.SampledAt {
			out.SampledAt = usage.SampledAt
		}
		out.Projects = append(out.Projects, usage)
	}
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].ProjectID < out.Projects[j].ProjectID })
	return out
}

func sampledReplicas(views []SeriesView) int {
	seen := map[string]bool{}
	for _, v := range views {
		if len(v.Samples) > 0 && v.Meta.ReplicaID != "" {
			seen[v.Meta.ReplicaID] = true
		}
	}
	return len(seen)
}

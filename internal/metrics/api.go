package metrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aetherix/aetherixcloud/internal/store"
)

// Path is the HTTP path served by Handler.
const Path = "/api/metrics"

// API serves local metrics and optionally aggregates peer series.
type API struct {
	Collector *Collector
	Store     store.Store
	Self      string
	// PeerFetch, when set, retrieves SeriesView lists from other machines.
	// latest asks for only the two newest samples; window>0 asks for samples
	// from the last window instead.
	PeerFetch    func(ctx context.Context, machineID, serviceID string, latest bool, window time.Duration) ([]SeriesView, error)
	Authenticate func(*http.Request) error
}

// Handler returns the authenticated metrics endpoint.
func (a *API) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.Authenticate != nil {
			if err := a.Authenticate(r); err != nil {
				http.Error(w, err.Error(), http.StatusUnauthorized)
				return
			}
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		svc := NormalizeServiceID(q.Get("service_id"))
		latest := q.Get("latest") == "1"
		window := windowFromQuery(q)
		localOnly := q.Get("local") == "1" || r.Header.Get("Ax-Proxied") != ""
		if q.Get("projects") == "1" {
			if window == 0 {
				window = 60 * time.Second
			}
			writeJSON(w, a.Projects(r.Context(), localOnly, window))
			return
		}
		if q.Get("overview") == "1" {
			writeJSON(w, a.Overview(r.Context(), localOnly))
			return
		}
		views := []SeriesView{}
		if a.Collector != nil {
			switch {
			case latest:
				views = a.Collector.Buffer.ForServiceTail(svc, 2)
			case window > 0:
				views = a.Collector.Buffer.ForServiceSince(svc, time.Now().Add(-window))
			default:
				views = a.Collector.Buffer.ForService(svc)
			}
		}
		if svc != "" {
			views = append(views, a.peerViews(r.Context(), localOnly, svc, latest, window)...)
		}
		// Aggregate for the UI: average series across replicas into cpu/mem/net.
		agg := Aggregate(views)
		writeJSON(w, Response{ServiceID: svc, Series: views, Aggregate: agg})
	})
}

// Overview returns current per-replica usage for every replica this node can
// observe. Peer machines are queried for their newest samples only.
func (a *API) Overview(ctx context.Context, localOnly bool) OverviewResponse {
	views := []SeriesView{}
	if a.Collector != nil {
		views = a.Collector.Buffer.ForServiceTail("", 2)
	}
	views = append(views, a.peerViews(ctx, localOnly, "", true, 0)...)
	return BuildOverview(views)
}

// peerViews queries every other machine holding a matching replica,
// concurrently, with a short timeout so one unreachable node cannot stall the
// dashboard. localOnly is set on proxied peer requests to prevent recursion.
func (a *API) peerViews(ctx context.Context, localOnly bool, serviceID string, latest bool, window time.Duration) []SeriesView {
	if localOnly || a.PeerFetch == nil || a.Store == nil {
		return nil
	}
	var where map[string]string
	if serviceID != "" {
		where = map[string]string{"service_id": serviceID}
	}
	reps, err := store.ListReplicas(ctx, a.Store, where)
	if err != nil {
		return nil
	}
	seen := map[string]bool{a.Self: true}
	var peers []string
	for _, rep := range reps {
		if rep.MachineId == "" || seen[rep.MachineId] {
			continue
		}
		seen[rep.MachineId] = true
		peers = append(peers, rep.MachineId)
	}
	var mu sync.Mutex
	var out []SeriesView
	var wg sync.WaitGroup
	for _, machineID := range peers {
		wg.Add(1)
		go func(machineID string) {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			peer, err := a.PeerFetch(pctx, machineID, serviceID, latest, window)
			if err != nil {
				return
			}
			mu.Lock()
			out = append(out, peer...)
			mu.Unlock()
		}(machineID)
	}
	wg.Wait()
	return out
}

// windowFromQuery parses ?window=<seconds>, clamped to [10s, 10m]. Zero means
// the parameter was absent or invalid.
func windowFromQuery(q url.Values) time.Duration {
	raw := q.Get("window")
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	d := time.Duration(n) * time.Second
	if d < 10*time.Second {
		return 10 * time.Second
	}
	if d > 10*time.Minute {
		return 10 * time.Minute
	}
	return d
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// Response is the JSON body of GET /api/metrics.
type Response struct {
	ServiceID string        `json:"service_id,omitempty"`
	Series    []SeriesView  `json:"series"`
	Aggregate AggregateView `json:"aggregate"`
}

// AggregateView is downsampled sparkline-friendly series.
type AggregateView struct {
	CPUPercent  []float64 `json:"cpu_percent"`
	MemoryUsage []float64 `json:"memory_usage"`
	NetRxBytes  []float64 `json:"net_rx_bytes"`
	NetTxBytes  []float64 `json:"net_tx_bytes"`
	Times       []int64   `json:"times"` // unix millis
}

// Aggregate merges replica series into aligned averages (up to 60 points).
func Aggregate(views []SeriesView) AggregateView { return aggregate(views, true) }

// SumViews merges replica series into aligned totals. Project usage uses it to
// add up every replica's CPU and memory at each point in time.
func SumViews(views []SeriesView) AggregateView { return aggregate(views, false) }

func aggregate(views []SeriesView, average bool) AggregateView {
	const points = 48
	if len(views) == 0 {
		return AggregateView{}
	}
	// Windowed fetches can return empty series for replicas that just started;
	// ignore them so the time axis still comes from a series with samples.
	nonEmpty := make([]SeriesView, 0, len(views))
	for _, v := range views {
		if len(v.Samples) > 0 {
			nonEmpty = append(nonEmpty, v)
		}
	}
	views = nonEmpty
	if len(views) == 0 {
		return AggregateView{}
	}
	// Pick the longest series as the time axis.
	best := views[0].Samples
	for _, v := range views[1:] {
		if len(v.Samples) > len(best) {
			best = v.Samples
		}
	}
	if len(best) == 0 {
		return AggregateView{}
	}
	step := 1
	if len(best) > points {
		step = len(best) / points
	}
	out := AggregateView{}
	for i := 0; i < len(best); i += step {
		t := best[i].Time
		var cpu, mem, rx, tx float64
		var n float64
		for _, v := range views {
			if s, ok := nearest(v.Samples, t); ok {
				cpu += s.CPUPercent
				mem += float64(s.MemoryUsage)
				rx += float64(s.NetRxBytes)
				tx += float64(s.NetTxBytes)
				n++
			}
		}
		if n == 0 {
			continue
		}
		div := 1.0
		if average {
			div = n
		}
		out.Times = append(out.Times, t.UnixMilli())
		out.CPUPercent = append(out.CPUPercent, cpu/div)
		out.MemoryUsage = append(out.MemoryUsage, mem/div)
		out.NetRxBytes = append(out.NetRxBytes, rx/div)
		out.NetTxBytes = append(out.NetTxBytes, tx/div)
	}
	return out
}

func nearest(samples []Sample, t interface{ UnixNano() int64 }) (Sample, bool) {
	if len(samples) == 0 {
		return Sample{}, false
	}
	target := t.UnixNano()
	best, bi := samples[0], 0
	bestDiff := abs64(best.Time.UnixNano() - target)
	for i, s := range samples[1:] {
		d := abs64(s.Time.UnixNano() - target)
		if d < bestDiff {
			best, bestDiff, bi = s, d, i+1
		}
		_ = bi
	}
	return best, true
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// Lazy mounts handlers once the collector is ready (same pattern as build.Lazy).
type Lazy struct{ h atomic.Pointer[http.Handler] }

func (l *Lazy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h := l.h.Load(); h != nil {
		(*h).ServeHTTP(w, r)
		return
	}
	http.Error(w, "starting", http.StatusServiceUnavailable)
}

func (l *Lazy) Set(h http.Handler) { l.h.Store(&h) }

// NormalizeServiceID trims query input.
func NormalizeServiceID(s string) string { return strings.TrimSpace(s) }

package metrics

import "sort"

// ReplicaUsage is the most recent resource sample for one replica, with
// network and disk counters converted to per-second rates.
type ReplicaUsage struct {
	ReplicaID string `json:"replica_id"`
	ServiceID string `json:"service_id"`
	MachineID string `json:"machine_id"`

	// CPUPercent is the Docker stat: 100 = one fully used core (can exceed 100).
	CPUPercent  float64 `json:"cpu_percent"`
	MemoryBytes uint64  `json:"memory_bytes"`

	NetRxBytesPerSec      float64 `json:"net_rx_bytes_per_sec"`
	NetTxBytesPerSec      float64 `json:"net_tx_bytes_per_sec"`
	BlockReadBytesPerSec  float64 `json:"block_read_bytes_per_sec"`
	BlockWriteBytesPerSec float64 `json:"block_write_bytes_per_sec"`

	SampledAt int64 `json:"sampled_at"` // unix milliseconds
}

// OverviewResponse is the body of GET /api/metrics?overview=1: current usage
// for every replica the cluster can observe. Services without samples are
// simply absent; the dashboard still lists them with zero usage.
type OverviewResponse struct {
	Replicas  []ReplicaUsage `json:"replicas"`
	SampledAt int64          `json:"sampled_at,omitempty"` // newest sample, unix milliseconds
}

// BuildOverview folds replica series into one latest-usage record per replica.
// Callers merge local and peer series first; duplicates resolve to the newest
// sample.
func BuildOverview(views []SeriesView) OverviewResponse {
	byReplica := make(map[string]ReplicaUsage, len(views))
	var newest int64
	for _, v := range views {
		if v.Meta.ServiceID == "" || v.Meta.ReplicaID == "" || len(v.Samples) == 0 {
			continue
		}
		latest := v.Samples[len(v.Samples)-1]
		rx, tx, read, write := sampleRates(v.Samples)
		u := ReplicaUsage{
			ReplicaID:             v.Meta.ReplicaID,
			ServiceID:             v.Meta.ServiceID,
			MachineID:             v.Meta.MachineID,
			CPUPercent:            latest.CPUPercent,
			MemoryBytes:           latest.MemoryUsage,
			NetRxBytesPerSec:      rx,
			NetTxBytesPerSec:      tx,
			BlockReadBytesPerSec:  read,
			BlockWriteBytesPerSec: write,
			SampledAt:             latest.Time.UnixMilli(),
		}
		if u.SampledAt > newest {
			newest = u.SampledAt
		}
		if prev, ok := byReplica[u.ReplicaID]; ok && prev.SampledAt >= u.SampledAt {
			continue
		}
		byReplica[u.ReplicaID] = u
	}
	out := OverviewResponse{Replicas: make([]ReplicaUsage, 0, len(byReplica)), SampledAt: newest}
	for _, u := range byReplica {
		out.Replicas = append(out.Replicas, u)
	}
	sort.Slice(out.Replicas, func(i, j int) bool {
		if out.Replicas[i].ServiceID != out.Replicas[j].ServiceID {
			return out.Replicas[i].ServiceID < out.Replicas[j].ServiceID
		}
		return out.Replicas[i].ReplicaID < out.Replicas[j].ReplicaID
	})
	return out
}

// sampleRates converts cumulative counters between the two newest samples into
// per-second rates. A counter reset (container restart) yields zero.
func sampleRates(samples []Sample) (rx, tx, read, write float64) {
	if len(samples) < 2 {
		return 0, 0, 0, 0
	}
	prev, cur := samples[len(samples)-2], samples[len(samples)-1]
	secs := cur.Time.Sub(prev.Time).Seconds()
	if secs <= 0 {
		return 0, 0, 0, 0
	}
	rate := func(cur, prev uint64) float64 {
		if cur < prev {
			return 0
		}
		return float64(cur-prev) / secs
	}
	return rate(cur.NetRxBytes, prev.NetRxBytes),
		rate(cur.NetTxBytes, prev.NetTxBytes),
		rate(cur.BlockRead, prev.BlockRead),
		rate(cur.BlockWrite, prev.BlockWrite)
}

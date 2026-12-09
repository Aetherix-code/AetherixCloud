// Package logarchive follows local containers and appends their output to the
// per-node retained log store. It is deliberately polling-based: a short pass
// every 15s plus a final pass before container removal keeps the archive
// current without holding hundreds of long-lived Docker streams.
package logarchive

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/logstore"
	"github.com/aetherix/aetherixcloud/internal/runtime"
	"github.com/aetherix/aetherixcloud/internal/store"
)

// DefaultRetention is the log retention window.
const DefaultRetention = 30 * 24 * time.Hour

// Collector archives logs for replicas running on this node.
type Collector struct {
	Logs      *logstore.Store
	Store     store.Store
	Runtime   runtime.Runtime
	Self      string
	Interval  time.Duration
	Retention time.Duration
	Logger    *slog.Logger

	// locks serialise archival per replica. A global lock would let one
	// large container delay the final archive of another during removal.
	locks sync.Map // replica key -> *sync.Mutex
}

func (c *Collector) interval() time.Duration {
	if c.Interval <= 0 {
		return 15 * time.Second
	}
	return c.Interval
}

func (c *Collector) retention() time.Duration {
	if c.Retention <= 0 {
		return DefaultRetention
	}
	return c.Retention
}

func (c *Collector) logger() *slog.Logger {
	if c.Logger == nil {
		return slog.Default()
	}
	return c.Logger
}

// Run archives on an interval and prunes once an hour until ctx is done.
func (c *Collector) Run(ctx context.Context) {
	if c.Logs == nil || c.Store == nil || c.Runtime == nil {
		return
	}
	c.archiveAll(ctx)
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	t := time.NewTicker(c.interval())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.archiveAll(ctx)
		case <-prune.C:
			c.prune(ctx)
		}
	}
}

func (c *Collector) archiveAll(ctx context.Context) {
	reps, err := store.ListReplicas(ctx, c.Store, map[string]string{"machine_id": c.Self})
	if err != nil {
		c.logger().Debug("log archive: list replicas", "err", err)
		return
	}
	for _, r := range reps {
		if r.ContainerId == "" {
			continue
		}
		if err := c.ArchiveReplica(ctx, r); err != nil {
			c.logger().Debug("log archive", "replica", r.Id, "err", err)
		}
	}
}

// ArchiveReplica copies any lines newer than the retained tail for r.
func (c *Collector) ArchiveReplica(ctx context.Context, r *v1.Replica) error {
	if r == nil {
		return nil
	}
	return c.ArchiveContainer(ctx, r.ContainerId, r.ServiceId, r.DeploymentId, r.Id, r.MachineId)
}

// ArchiveContainer archives one container identified by its runtime labels.
// The reconciler calls it immediately before a container is stopped/removed.
func (c *Collector) ArchiveContainer(ctx context.Context, containerID, serviceID, deploymentID, replicaID, machineID string) error {
	if c.Logs == nil || c.Runtime == nil || containerID == "" || serviceID == "" || replicaID == "" {
		return nil
	}
	lock, _ := c.locks.LoadOrStore(serviceID+"/"+replicaID, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	meta := logstore.Meta{ServiceID: serviceID, DeploymentID: deploymentID, ReplicaID: replicaID, MachineID: machineID}
	opts := runtime.LogOptions{Tail: -1}
	if last, ok, err := c.Logs.LastTime(meta); err == nil && ok {
		opts.Since = last.Add(time.Nanosecond)
	}
	ch, err := c.Runtime.StreamLogs(ctx, containerID, opts)
	if err != nil {
		return err
	}
	var batch []logstore.Entry
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := c.Logs.AppendBatch(meta, batch)
		batch = batch[:0]
		return err
	}
	for ll := range ch {
		batch = append(batch, logstore.Entry{Time: ll.Time, Meta: meta, Stream: ll.Stream, Line: ll.Line})
		if len(batch) >= 500 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

func (c *Collector) prune(ctx context.Context) {
	active := map[string]bool{}
	if reps, err := store.ListReplicas(ctx, c.Store, map[string]string{"machine_id": c.Self}); err == nil {
		for _, r := range reps {
			if r.ContainerId != "" {
				active[r.Id] = true
			}
		}
	}
	if err := c.Logs.Prune(c.retention(), active, time.Now()); err != nil {
		c.logger().Warn("log prune", "err", err)
	}
}

// RetentionFromEnv reads AX_LOG_RETENTION_DAYS (default 30 days, clamped to
// [1, 365] days).
func RetentionFromEnv() time.Duration {
	days := 30
	if raw := strings.TrimSpace(os.Getenv("AX_LOG_RETENTION_DAYS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			days = n
		}
	}
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	return time.Duration(days) * 24 * time.Hour
}

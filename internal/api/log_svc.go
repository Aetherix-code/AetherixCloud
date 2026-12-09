package api

import (
	"context"
	"errors"
	"io"
	"sort"
	"sync"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/gen/aetherix/v1/aetherixv1connect"
	"github.com/aetherix/aetherixcloud/internal/logstore"
	"github.com/aetherix/aetherixcloud/internal/runtime"
	"github.com/aetherix/aetherixcloud/internal/store"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const proxiedHeader = "Ax-Proxied"

type logSvc struct{ *server }

func (s *logSvc) StreamLogs(ctx context.Context, req *connect.Request[v1.StreamLogsRequest], stream *connect.ServerStream[v1.LogEntry]) error {
	if req.Msg.ServiceId == "" {
		return errInvalid("service_id is required")
	}
	proxied := req.Header().Get(proxiedHeader) != ""
	// Past deployments (and explicit time ceilings) are served from the
	// retained on-disk archive, including retired containers.
	if s.Logs != nil && (req.Msg.Until != nil || (!req.Msg.Follow && req.Msg.DeploymentId != "")) {
		return s.historicalLogs(ctx, req.Msg, proxied, stream)
	}

	where := map[string]string{"service_id": req.Msg.ServiceId}
	reps, err := store.ListReplicas(ctx, s.Store, where)
	if err != nil {
		return internalErr(err)
	}
	var targets []*v1.Replica
	for _, r := range reps {
		if req.Msg.ReplicaId != "" && r.Id != req.Msg.ReplicaId {
			continue
		}
		if req.Msg.DeploymentId != "" && r.DeploymentId != req.Msg.DeploymentId {
			continue
		}
		if r.ContainerId == "" || (!r.DesiredRunning && r.State == v1.ReplicaState_REPLICA_STATE_STOPPED) {
			continue
		}
		targets = append(targets, r)
	}
	if req.Msg.ReplicaId != "" && len(targets) == 0 {
		return errNotFound("replica", req.Msg.ReplicaId)
	}
	var mu sync.Mutex
	send := func(e *v1.LogEntry) error { mu.Lock(); defer mu.Unlock(); return stream.Send(e) }
	var wg sync.WaitGroup
	errs := make(chan error, len(targets))
	for _, r := range targets {
		local := s.State == nil || r.MachineId == s.State.MachineID
		if !local && proxied {
			continue // peers only serve their own replicas
		}
		wg.Add(1)
		go func(r *v1.Replica) {
			defer wg.Done()
			if local {
				errs <- s.localLogs(ctx, r, req.Msg, send)
			} else {
				errs <- s.remoteLogs(ctx, r, req.Msg, send)
			}
		}(r)
	}
	wg.Wait()
	close(errs)
	var first error
	for e := range errs {
		if e != nil && first == nil && ctx.Err() == nil {
			first = e
		}
	}
	return first
}

func (s *logSvc) localLogs(ctx context.Context, r *v1.Replica, q *v1.StreamLogsRequest, send func(*v1.LogEntry) error) error {
	if s.Runtime == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("no container runtime on this node"))
	}
	opts := runtime.LogOptions{Follow: q.Follow, Tail: int(q.Tail)}
	if q.Since != nil {
		opts.Since = q.Since.AsTime()
	}
	ch, err := s.Runtime.StreamLogs(ctx, r.ContainerId, opts)
	if err != nil {
		return err
	}
	for ll := range ch {
		e := &v1.LogEntry{Time: timestamppb.New(ll.Time), ReplicaId: r.Id, MachineId: r.MachineId,
			DeploymentId: r.DeploymentId, Stream: ll.Stream, Line: ll.Line}
		if err := send(e); err != nil {
			return err
		}
	}
	return nil
}

func (s *logSvc) remoteLogs(ctx context.Context, r *v1.Replica, q *v1.StreamLogsRequest, send func(*v1.LogEntry) error) error {
	m, err := store.GetMachine(ctx, s.Store, r.MachineId)
	if err != nil {
		return err
	}
	c := aetherixv1connect.NewLogServiceClient(s.HTTPClient, s.PeerURL(m.MeshIp), connect.WithGRPC())
	creq := connect.NewRequest(&v1.StreamLogsRequest{ServiceId: q.ServiceId, ReplicaId: r.Id, Follow: q.Follow,
		Tail: q.Tail, Since: q.Since, Timestamps: q.Timestamps, DeploymentId: q.DeploymentId, Until: q.Until})
	creq.Header().Set(proxiedHeader, "1")
	st, err := c.StreamLogs(ctx, creq)
	if err != nil {
		return err
	}
	defer st.Close()
	for st.Receive() {
		if err := send(st.Msg()); err != nil {
			return err
		}
	}
	if err := st.Err(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// historicalLogs merges retained archive files locally and, unless this is a
// proxied peer hop, from every other node. Results are chronological.
func (s *logSvc) historicalLogs(ctx context.Context, q *v1.StreamLogsRequest, proxied bool, stream *connect.ServerStream[v1.LogEntry]) error {
	tail := clampLogTail(q.Tail)
	filter := logstore.Filter{ServiceID: q.ServiceId, DeploymentID: q.DeploymentId, ReplicaID: q.ReplicaId}
	if q.Since != nil {
		filter.Since = q.Since.AsTime()
	}
	if q.Until != nil {
		filter.Until = q.Until.AsTime()
	}

	var mu sync.Mutex
	var entries []*v1.LogEntry
	local := func() {
		if s.Logs == nil {
			return
		}
		_ = s.Logs.Replay(filter, tail, func(e logstore.Entry) error {
			mu.Lock()
			entries = append(entries, logEntryFromStore(e))
			mu.Unlock()
			return nil
		})
	}
	local()

	if !proxied {
		var wg sync.WaitGroup
		for _, m := range s.peerMachines(ctx) {
			wg.Add(1)
			go func(m *v1.Machine) {
				defer wg.Done()
				pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				c := aetherixv1connect.NewLogServiceClient(s.HTTPClient, s.PeerURL(m.MeshIp), connect.WithGRPC())
				creq := connect.NewRequest(&v1.StreamLogsRequest{ServiceId: q.ServiceId, ReplicaId: q.ReplicaId,
					Follow: false, Tail: q.Tail, Since: q.Since, Timestamps: q.Timestamps, DeploymentId: q.DeploymentId, Until: q.Until})
				creq.Header().Set(proxiedHeader, "1")
				st, err := c.StreamLogs(pctx, creq)
				if err != nil {
					return
				}
				defer st.Close()
				for st.Receive() {
					e := st.Msg()
					mu.Lock()
					entries = append(entries, e)
					mu.Unlock()
				}
			}(m)
		}
		wg.Wait()
	}

	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i].Time, entries[j].Time
		if a == nil || b == nil {
			return a != nil
		}
		return a.AsTime().Before(b.AsTime())
	})
	if tail > 0 && len(entries) > tail {
		entries = entries[len(entries)-tail:]
	}
	for _, e := range entries {
		if err := stream.Send(e); err != nil {
			return err
		}
	}
	return nil
}

// SearchLogs searches the retained archive across the cluster, newest first.
func (s *logSvc) SearchLogs(ctx context.Context, req *connect.Request[v1.SearchLogsRequest]) (*connect.Response[v1.SearchLogsResponse], error) {
	if req.Msg.ServiceId == "" {
		return nil, errInvalid("service_id is required")
	}
	proxied := req.Header().Get(proxiedHeader) != ""
	limit := int(req.Msg.Limit)
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	filter := logstore.Filter{ServiceID: req.Msg.ServiceId, DeploymentID: req.Msg.DeploymentId,
		ReplicaID: req.Msg.ReplicaId, Query: req.Msg.Query}
	if req.Msg.Since != nil {
		filter.Since = req.Msg.Since.AsTime()
	}
	if req.Msg.Until != nil {
		filter.Until = req.Msg.Until.AsTime()
	}

	var mu sync.Mutex
	var entries []*v1.LogEntry
	truncated := false
	localSearch := func() {
		if s.Logs == nil {
			return
		}
		matches, cut, err := s.Logs.Search(filter, limit)
		if err != nil {
			return
		}
		mu.Lock()
		for _, e := range matches {
			entries = append(entries, logEntryFromStore(e))
		}
		truncated = truncated || cut
		mu.Unlock()
	}
	localSearch()

	if !proxied {
		var wg sync.WaitGroup
		for _, m := range s.peerMachines(ctx) {
			wg.Add(1)
			go func(m *v1.Machine) {
				defer wg.Done()
				pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				c := aetherixv1connect.NewLogServiceClient(s.HTTPClient, s.PeerURL(m.MeshIp), connect.WithGRPC())
				creq := connect.NewRequest(&v1.SearchLogsRequest{ServiceId: req.Msg.ServiceId, DeploymentId: req.Msg.DeploymentId,
					ReplicaId: req.Msg.ReplicaId, Query: req.Msg.Query, Since: req.Msg.Since, Until: req.Msg.Until, Limit: int32(limit)})
				creq.Header().Set(proxiedHeader, "1")
				res, err := c.SearchLogs(pctx, creq)
				if err != nil {
					return
				}
				mu.Lock()
				entries = append(entries, res.Msg.Entries...)
				truncated = truncated || res.Msg.Truncated
				mu.Unlock()
			}(m)
		}
		wg.Wait()
	}

	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i].Time, entries[j].Time
		if a == nil || b == nil {
			return a != nil
		}
		return a.AsTime().After(b.AsTime())
	})
	if len(entries) > limit {
		entries = entries[:limit]
		truncated = true
	}
	return connect.NewResponse(&v1.SearchLogsResponse{Entries: entries, Truncated: truncated}), nil
}

// StreamBuildLogs is implemented by the build worker (mounted separately).
func (s *logSvc) StreamBuildLogs(context.Context, *connect.Request[v1.StreamBuildLogsRequest], *connect.ServerStream[v1.LogEntry]) error {
	return connect.NewError(connect.CodeUnimplemented, errors.New("build logs are provided by the build worker"))
}

func (s *logSvc) peerMachines(ctx context.Context) []*v1.Machine {
	if s.Store == nil {
		return nil
	}
	ms, err := store.ListMachines(ctx, s.Store)
	if err != nil {
		return nil
	}
	self := ""
	if s.State != nil {
		self = s.State.MachineID
	}
	var out []*v1.Machine
	for _, m := range ms {
		if m.Id == self || m.MeshIp == "" || m.State == v1.MachineState_MACHINE_STATE_DOWN {
			continue
		}
		out = append(out, m)
	}
	return out
}

func logEntryFromStore(e logstore.Entry) *v1.LogEntry {
	return &v1.LogEntry{Time: timestamppb.New(e.Time), ReplicaId: e.ReplicaID, MachineId: e.MachineID,
		DeploymentId: e.DeploymentID, Stream: e.Stream, Line: e.Line}
}

func clampLogTail(v int32) int {
	switch {
	case v < 0:
		return 10000
	case v == 0:
		return 1000
	case v > 10000:
		return 10000
	default:
		return int(v)
	}
}

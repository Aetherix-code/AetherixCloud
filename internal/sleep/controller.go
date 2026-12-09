package sleep

import (
	"context"
	"log/slog"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/lease"
	"github.com/aetherix/aetherixcloud/internal/store"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ControllerLease is held by the node that decides when services sleep.
const ControllerLease = "sleep-controller"

// Controller scales idle services to zero under a cluster-wide lease.
type Controller struct {
	Store    store.Store
	Leases   *lease.Manager
	Interval time.Duration
	TTL      time.Duration
	Now      func() time.Time
	Logger   *slog.Logger
}

func (c *Controller) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Controller) log() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

// Run blocks while holding the sleep-controller lease.
func (c *Controller) Run(ctx context.Context) {
	ttl := c.TTL
	if ttl == 0 {
		ttl = 15 * time.Second
	}
	iv := c.Interval
	if iv == 0 {
		iv = 15 * time.Second
	}
	c.Leases.Run(ctx, ControllerLease, ttl, func(ctx context.Context, _ *lease.Lease) {
		t := time.NewTicker(iv)
		defer t.Stop()
		for {
			if err := c.Tick(ctx); err != nil && ctx.Err() == nil {
				c.log().Warn("sleep pass failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
}

// Tick performs one idle evaluation pass.
func (c *Controller) Tick(ctx context.Context) error {
	services, err := store.ListServices(ctx, c.Store, nil)
	if err != nil {
		return err
	}
	domains, err := store.ListDomains(ctx, c.Store, "")
	if err != nil {
		return err
	}
	hasDomain := map[string]bool{}
	for _, d := range domains {
		hasDomain[d.ServiceId] = true
	}
	now := c.now()
	for _, svc := range services {
		if !Enabled(svc) || Sleeping(svc) {
			continue
		}
		if svc.Spec.GetMode() == v1.ServiceMode_SERVICE_MODE_GLOBAL {
			continue
		}
		if svc.Spec.GetReplicas() == 0 || svc.ActiveDeploymentId == "" || !hasDomain[svc.Id] {
			continue
		}
		dep, err := store.GetDeployment(ctx, c.Store, svc.ActiveDeploymentId)
		if err != nil || dep.GetStatus() != v1.DeploymentStatus_DEPLOYMENT_STATUS_ACTIVE {
			continue
		}
		last := time.Time{}
		if svc.Sleep != nil && svc.Sleep.LastActivity != nil {
			last = svc.Sleep.LastActivity.AsTime()
		}
		if last.IsZero() {
			Touch(svc, now)
			svc.UpdatedAt = timestamppb.New(now)
			if err := store.PutService(ctx, c.Store, svc); err != nil {
				return err
			}
			continue
		}
		if now.Sub(last) < Idle(svc) {
			continue
		}
		SetSleeping(svc, true, now, "Scaled to zero after idle")
		svc.UpdatedAt = timestamppb.New(now)
		if err := store.PutService(ctx, c.Store, svc); err != nil {
			return err
		}
		c.log().Info("service slept", "service", svc.Name, "idle", Idle(svc).String())
	}
	return nil
}

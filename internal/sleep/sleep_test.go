package sleep

import (
	"context"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func service(id string, enabled bool, idle int32) *v1.Service {
	return &v1.Service{Id: id, Spec: &v1.ServiceSpec{Replicas: 2, Sleep: &v1.SleepPolicy{Enabled: enabled, IdleMinutes: idle}}}
}

func TestPolicyAndEffectiveReplicas(t *testing.T) {
	svc := service("s1", true, 0)
	require.True(t, Enabled(svc))
	require.Equal(t, 15*time.Minute, Idle(svc))
	require.Equal(t, int32(2), EffectiveReplicas(svc, 2))
	SetSleeping(svc, true, time.Now(), "idle")
	require.True(t, Sleeping(svc))
	require.Equal(t, int32(0), EffectiveReplicas(svc, 2))
	SetSleeping(svc, false, time.Now(), "wake")
	require.False(t, Sleeping(svc))
	require.Equal(t, int32(2), EffectiveReplicas(svc, 2))
}

func TestControllerSleepsIdleHTTPService(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	now := time.Unix(1_800_000_000, 0)
	svc := service("s1", true, 1)
	svc.Name = "web"
	svc.ActiveDeploymentId = "d1"
	svc.Sleep = &v1.SleepState{LastActivity: timestamppb.New(now.Add(-2 * time.Minute))}
	require.NoError(t, store.PutService(ctx, st, svc))
	require.NoError(t, store.PutDeployment(ctx, st, &v1.Deployment{Id: "d1", ServiceId: "s1", Status: v1.DeploymentStatus_DEPLOYMENT_STATUS_ACTIVE}))
	require.NoError(t, store.PutDomain(ctx, st, &v1.Domain{Id: "dom1", ServiceId: "s1", Hostname: "web.example.com"}))

	c := &Controller{Store: st, Now: func() time.Time { return now }}
	require.NoError(t, c.Tick(ctx))
	got, err := store.GetService(ctx, st, "s1")
	require.NoError(t, err)
	require.True(t, Sleeping(got))

	// A service with recent activity must not sleep.
	recent := service("s2", true, 1)
	recent.Name = "api"
	recent.ActiveDeploymentId = "d2"
	recent.Sleep = &v1.SleepState{LastActivity: timestamppb.New(now.Add(-10 * time.Second))}
	require.NoError(t, store.PutService(ctx, st, recent))
	require.NoError(t, store.PutDeployment(ctx, st, &v1.Deployment{Id: "d2", ServiceId: "s2", Status: v1.DeploymentStatus_DEPLOYMENT_STATUS_ACTIVE}))
	require.NoError(t, store.PutDomain(ctx, st, &v1.Domain{Id: "dom2", ServiceId: "s2", Hostname: "api.example.com"}))
	require.NoError(t, c.Tick(ctx))
	got, err = store.GetService(ctx, st, "s2")
	require.NoError(t, err)
	require.False(t, Sleeping(got))
}

package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/sleep"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestSleepAndWakeService(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	svc := &v1.Service{Id: "s1", Name: "web", Spec: &v1.ServiceSpec{
		Replicas: 2, Sleep: &v1.SleepPolicy{Enabled: true, IdleMinutes: 15},
	}}
	require.NoError(t, store.PutService(ctx, st, svc))
	s := &serviceSvc{&server{Deps: Deps{Store: st}}}

	res, err := s.SleepService(ctx, connect.NewRequest(&v1.SleepServiceRequest{ServiceId: "s1"}))
	require.NoError(t, err)
	require.True(t, res.Msg.Service.Sleep.Sleeping)

	got, err := store.GetService(ctx, st, "s1")
	require.NoError(t, err)
	require.True(t, sleep.Sleeping(got))
	require.Equal(t, int32(0), sleep.EffectiveReplicas(got, got.Spec.Replicas))

	wake, err := s.WakeService(ctx, connect.NewRequest(&v1.WakeServiceRequest{ServiceId: "s1"}))
	require.NoError(t, err)
	require.False(t, wake.Msg.Service.Sleep.Sleeping)

	// Sleep requires the policy to be enabled.
	plain := &v1.Service{Id: "s2", Name: "plain", Spec: &v1.ServiceSpec{Replicas: 1}}
	require.NoError(t, store.PutService(ctx, st, plain))
	_, err = s.SleepService(ctx, connect.NewRequest(&v1.SleepServiceRequest{ServiceId: "s2"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

package reconciler

import (
	"context"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/sleep"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestSleepingServiceIsScaledToZero(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m1", Name: "m1", State: v1.MachineState_MACHINE_STATE_UP}))
	svc := &v1.Service{Id: "s1", Name: "web", ActiveDeploymentId: "d1",
		Spec: &v1.ServiceSpec{Replicas: 2, Sleep: &v1.SleepPolicy{Enabled: true}}}
	sleep.SetSleeping(svc, true, time.Now(), "test")
	require.NoError(t, store.PutService(ctx, st, svc))
	require.NoError(t, store.PutDeployment(ctx, st, &v1.Deployment{Id: "d1", ServiceId: "s1", Status: v1.DeploymentStatus_DEPLOYMENT_STATUS_ACTIVE, Spec: &v1.ServiceSpec{Replicas: 2}}))
	for _, id := range []string{"r1", "r2"} {
		require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: id, ServiceId: "s1", DeploymentId: "d1", MachineId: "m1",
			State: v1.ReplicaState_REPLICA_STATE_RUNNING, DesiredRunning: true, ContainerIp: "10.0.0." + id[len(id)-1:],
			UpdatedAt: timestamppb.Now()}))
	}
	c := &Controller{Store: st}
	require.NoError(t, c.RunOnce(ctx, 1))
	reps, err := store.ListReplicas(ctx, st, map[string]string{"service_id": "s1"})
	require.NoError(t, err)
	for _, r := range reps {
		require.False(t, r.DesiredRunning, "replica %s should be retired", r.Id)
	}
}

type sleepRollout struct {
	rolloutCalls int
	retireCalls  int
	retireSpec   *v1.ServiceSpec
}

func (f *sleepRollout) Rollout(context.Context, RolloutInput) (bool, bool, error) {
	f.rolloutCalls++
	return false, false, nil
}

func (f *sleepRollout) Retire(ctx context.Context, in RolloutInput, remove, _ []*v1.Replica) (bool, error) {
	f.retireCalls++
	f.retireSpec = in.Deployment.Spec
	for _, r := range remove {
		r.DesiredRunning = false
		r.State = v1.ReplicaState_REPLICA_STATE_STOPPING
		if err := store.PutReplica(ctx, in.Store, r); err != nil {
			return false, err
		}
	}
	return true, nil
}

func TestSleepingSkipsRolloutAndRetiresWithZeroReplicas(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m1", Name: "m1", State: v1.MachineState_MACHINE_STATE_UP}))
	svc := &v1.Service{Id: "s1", Name: "web", ActiveDeploymentId: "d1",
		Spec: &v1.ServiceSpec{Replicas: 2, Sleep: &v1.SleepPolicy{Enabled: true}}}
	sleep.SetSleeping(svc, true, time.Now(), "test")
	require.NoError(t, store.PutService(ctx, st, svc))
	require.NoError(t, store.PutDeployment(ctx, st, &v1.Deployment{Id: "d1", ServiceId: "s1",
		Status: v1.DeploymentStatus_DEPLOYMENT_STATUS_ACTIVE, Spec: &v1.ServiceSpec{Replicas: 2}}))
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "r1", ServiceId: "s1", DeploymentId: "d1", MachineId: "m1",
		State: v1.ReplicaState_REPLICA_STATE_RUNNING, DesiredRunning: true, ContainerIp: "10.0.0.10", UpdatedAt: timestamppb.Now()}))

	fake := &sleepRollout{}
	c := &Controller{Store: st, Rollout: fake}
	require.NoError(t, c.RunOnce(ctx, 1))
	require.Zero(t, fake.rolloutCalls, "rollout must be skipped while sleeping")
	require.Equal(t, 1, fake.retireCalls)
	require.NotNil(t, fake.retireSpec)
	require.Equal(t, int32(0), fake.retireSpec.Replicas, "retire must see effective zero replicas")
	reps, err := store.ListReplicas(ctx, st, map[string]string{"service_id": "s1"})
	require.NoError(t, err)
	require.False(t, reps[0].DesiredRunning)
}

package sleep

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestProxyForwardsAndWakes(t *testing.T) {
	ctx := context.Background()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "upstream:%s", r.URL.Path)
	}))
	defer up.Close()
	u, _ := url.Parse(up.URL)
	host, port, _ := net.SplitHostPort(u.Host)

	st := store.NewMemory()
	svc := &v1.Service{Id: "s1", Name: "web", ActiveDeploymentId: "d1",
		Spec:  &v1.ServiceSpec{Replicas: 1, Sleep: &v1.SleepPolicy{Enabled: true}},
		Sleep: &v1.SleepState{Sleeping: true, Message: "asleep"}}
	require.NoError(t, store.PutService(ctx, st, svc))
	require.NoError(t, store.PutDeployment(ctx, st, &v1.Deployment{Id: "d1", ServiceId: "s1", Status: v1.DeploymentStatus_DEPLOYMENT_STATUS_ACTIVE}))
	require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: "r1", ServiceId: "s1", DeploymentId: "d1",
		MachineId: "m1", ContainerIp: host, State: v1.ReplicaState_REPLICA_STATE_RUNNING, DesiredRunning: true}))

	p := &Proxy{Store: st, Token: "tok", Addr: "127.0.0.1:0"}
	p.init()
	r := httptest.NewRequest(http.MethodGet, "/hello?x=1", nil)
	r.Header.Set(HeaderService, "s1")
	r.Header.Set(HeaderPort, port)
	r.Header.Set(HeaderToken, "tok")
	w := httptest.NewRecorder()
	p.serve(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "upstream:/hello", w.Body.String())
	got, err := store.GetService(ctx, st, "s1")
	require.NoError(t, err)
	require.False(t, got.Sleep.Sleeping, "request must wake the service")
	require.NotNil(t, got.Sleep.LastActivity)

	// Wrong token is rejected.
	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.Header.Set(HeaderToken, "nope")
	bw := httptest.NewRecorder()
	p.serve(bw, bad)
	require.Equal(t, http.StatusForbidden, bw.Code)

	// A stopped service (not sleeping) is not implicitly restarted.
	stopped := &v1.Service{Id: "s2", Name: "stopped", Spec: &v1.ServiceSpec{Replicas: 0, Sleep: &v1.SleepPolicy{Enabled: true}}}
	require.NoError(t, store.PutService(ctx, st, stopped))
	sr := httptest.NewRequest(http.MethodGet, "/", nil)
	sr.Header.Set(HeaderService, "s2")
	sr.Header.Set(HeaderPort, port)
	sr.Header.Set(HeaderToken, "tok")
	sw := httptest.NewRecorder()
	p.serve(sw, sr)
	require.Equal(t, http.StatusServiceUnavailable, sw.Code)
	require.Contains(t, sw.Body.String(), "This service is stopped.")
	_ = time.Second
}

func TestReadyIPSkipsUnreachableReplica(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	u, _ := url.Parse(up.URL)
	host, port, _ := net.SplitHostPort(u.Host)

	ctx := context.Background()
	st := store.NewMemory()
	svc := &v1.Service{Id: "s1", Name: "web", ActiveDeploymentId: "d1",
		Spec: &v1.ServiceSpec{Replicas: 2, Sleep: &v1.SleepPolicy{Enabled: true}}}
	require.NoError(t, store.PutService(ctx, st, svc))
	for i, ip := range []string{"127.0.0.2", host} {
		require.NoError(t, store.PutReplica(ctx, st, &v1.Replica{Id: fmt.Sprintf("r%d", i), ServiceId: "s1", DeploymentId: "d1",
			MachineId: "m1", ContainerIp: ip, State: v1.ReplicaState_REPLICA_STATE_RUNNING, DesiredRunning: true}))
	}
	p := &Proxy{Store: st, Token: "tok"}
	p.init()
	got, ok := p.readyIP(ctx, svc, mustAtoi(port), true)
	require.True(t, ok)
	require.Equal(t, host, got)
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

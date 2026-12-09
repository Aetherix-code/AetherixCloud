package ingress

import (
	"testing"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/stretchr/testify/require"
)

func TestSleepServiceRoutesThroughWakeProxy(t *testing.T) {
	in := Input{
		Options: Options{WakeAddr: "127.0.0.1:8091", WakeToken: "tok"},
		Domains: []*v1.Domain{{Id: "d1", ServiceId: "s1", Hostname: "web.example.com", Port: 3000}},
		Services: map[string]*v1.Service{"s1": {Id: "s1", Spec: &v1.ServiceSpec{
			Replicas: 1, Sleep: &v1.SleepPolicy{Enabled: true},
		}}},
	}
	cfg, _ := Generate(in)
	routes := cfg["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)["ax"].(map[string]any)["routes"].([]any)
	require.Len(t, routes, 1)
	handle := routes[0].(map[string]any)["handle"].([]any)
	require.Len(t, handle, 2)
	headers := handle[0].(map[string]any)
	require.Equal(t, "headers", headers["handler"])
	set := headers["request"].(map[string]any)["set"].(map[string]any)
	require.Equal(t, []string{"s1"}, set["X-Ax-Sleep-Service"])
	require.Equal(t, []string{"3000"}, set["X-Ax-Sleep-Port"])
	require.Equal(t, []string{"tok"}, set["X-Ax-Sleep-Token"])
	proxy := handle[1].(map[string]any)
	require.Equal(t, "reverse_proxy", proxy["handler"])
	ups := proxy["upstreams"].([]any)
	require.Equal(t, "127.0.0.1:8091", ups[0].(map[string]any)["dial"])
}

func TestNonSleepServiceUsesDirectUpstream(t *testing.T) {
	in := Input{
		Options:  Options{WakeAddr: "127.0.0.1:8091"},
		Domains:  []*v1.Domain{{Id: "d1", ServiceId: "s1", Hostname: "web.example.com", Port: 3000}},
		Services: map[string]*v1.Service{"s1": {Id: "s1", Spec: &v1.ServiceSpec{Replicas: 1}}},
		Replicas: []*v1.Replica{{Id: "r1", ServiceId: "s1", DeploymentId: "dep1", DesiredRunning: true,
			State: v1.ReplicaState_REPLICA_STATE_RUNNING, ContainerIp: "10.210.1.10", MachineId: "m1"}},
		Machines: map[string]*v1.Machine{"m1": {Id: "m1", State: v1.MachineState_MACHINE_STATE_UP}},
	}
	cfg, _ := Generate(in)
	routes := cfg["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)["ax"].(map[string]any)["routes"].([]any)
	handle := routes[0].(map[string]any)["handle"].([]any)
	require.Equal(t, "reverse_proxy", handle[0].(map[string]any)["handler"])
	ups := handle[0].(map[string]any)["upstreams"].([]any)
	require.Equal(t, "10.210.1.10:3000", ups[0].(map[string]any)["dial"])
}

func TestStoppedServiceUsesStaticResponse(t *testing.T) {
	in := Input{
		Options: Options{WakeAddr: "127.0.0.1:8091", WakeToken: "tok"},
		Domains: []*v1.Domain{{Id: "d1", ServiceId: "s1", Hostname: "web.example.com", Port: 3000}},
		Services: map[string]*v1.Service{"s1": {Id: "s1", Spec: &v1.ServiceSpec{
			Replicas: 0, Sleep: &v1.SleepPolicy{Enabled: true},
		}}},
	}
	cfg, _ := Generate(in)
	routes := cfg["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)["ax"].(map[string]any)["routes"].([]any)
	handle := routes[0].(map[string]any)["handle"].([]any)
	require.Len(t, handle, 1)
	static := handle[0].(map[string]any)
	require.Equal(t, "static_response", static["handler"])
	require.Equal(t, "This service is stopped.", static["body"])
}

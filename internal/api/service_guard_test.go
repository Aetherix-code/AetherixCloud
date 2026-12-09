package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/auth"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func principalCtx(role v1.Role, scopes ...string) context.Context {
	return auth.WithPrincipal(context.Background(), &auth.Principal{Role: role, Scopes: scopes})
}

func TestValidateServiceSpecVolumes(t *testing.T) {
	deploy := principalCtx(v1.Role_ROLE_DEVELOPER, "deploy")
	admin := principalCtx(v1.Role_ROLE_ADMIN, "admin")

	spec := func(vols ...*v1.VolumeMount) *v1.ServiceSpec {
		return &v1.ServiceSpec{Volumes: vols}
	}
	require.NoError(t, validateServiceSpec(deploy, spec(&v1.VolumeMount{Source: "data", Target: "/data"})))
	require.Error(t, validateServiceSpec(deploy, spec(&v1.VolumeMount{Source: "/var/run/docker.sock", Target: "/sock"})))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(validateServiceSpec(deploy,
		spec(&v1.VolumeMount{Source: "/", Target: "/host"}))))
	require.NoError(t, validateServiceSpec(admin, spec(&v1.VolumeMount{Source: "/data", Target: "/data"})))
	require.Error(t, validateServiceSpec(deploy, spec(&v1.VolumeMount{Source: "data", Target: "relative"})))
	require.Error(t, validateServiceSpec(deploy, spec(&v1.VolumeMount{Source: "../escape", Target: "/x"})))
	require.Error(t, validateServiceSpec(deploy, spec(&v1.VolumeMount{Source: "data", Target: "/"})))
}

func TestValidateDomainHostReserved(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutCluster(ctx, st, &v1.Cluster{Id: "c1", Domain: "example.com", DashboardHost: "cloud.example.com"}))
	deploy := principalCtx(v1.Role_ROLE_DEVELOPER, "deploy")
	admin := principalCtx(v1.Role_ROLE_ADMIN, "admin")

	require.Error(t, validateDomainHost(deploy, st, "cloud.example.com"))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(validateDomainHost(deploy, st, "cloud.example.com")))
	require.Error(t, validateDomainHost(deploy, st, "dashboard.example.com"))
	require.Error(t, validateDomainHost(deploy, st, "*.example.com"))
	require.NoError(t, validateDomainHost(deploy, st, "app.example.com"))
	require.NoError(t, validateDomainHost(admin, st, "cloud.example.com"))
}

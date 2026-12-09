package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestTrustMesh(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutMachine(ctx, st, &v1.Machine{Id: "m1", MeshIp: "10.210.1.1"}))
	h := trustMesh(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }), st)

	for _, tc := range []struct {
		addr string
		want int
	}{
		{"127.0.0.1:41234", http.StatusNoContent},
		{"[::1]:41234", http.StatusNoContent},
		{"10.210.1.1:41234", http.StatusNoContent},   // registered WireGuard peer
		{"10.210.1.150:41234", http.StatusForbidden}, // service container
		{"10.210.2.1:41234", http.StatusForbidden},   // unknown peer
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/host-exec/ws", nil)
		r.RemoteAddr = tc.addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equalf(t, tc.want, w.Code, "remote %s", tc.addr)
	}
}

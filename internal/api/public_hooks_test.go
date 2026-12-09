package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/auth"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestPublicHookGuard(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	authn, err := auth.NewAuthenticator(st, key)
	require.NoError(t, err)

	viewer, err := auth.CreateUser(ctx, st, "viewer@example.com", "", "password1", v1.Role_ROLE_VIEWER)
	require.NoError(t, err)
	readTok, _, err := auth.CreateUserToken(ctx, st, viewer.Id, "read", []string{"read"}, time.Hour)
	require.NoError(t, err)
	dev, err := auth.CreateUser(ctx, st, "dev@example.com", "", "password1", v1.Role_ROLE_DEVELOPER)
	require.NoError(t, err)
	deployTok, _, err := auth.CreateUserToken(ctx, st, dev.Id, "deploy", []string{"deploy"}, time.Hour)
	require.NoError(t, err)
	admin, err := auth.CreateUser(ctx, st, "admin@example.com", "", "password1", v1.Role_ROLE_ADMIN)
	require.NoError(t, err)
	adminTok, _, err := auth.CreateUserToken(ctx, st, admin.Id, "admin", []string{"admin"}, time.Hour)
	require.NoError(t, err)

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := PublicHookGuard(ok, authn)

	check := func(method, path, token string, header http.Header, want int) {
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range header {
			r.Header[k] = v
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equalf(t, want, w.Code, "%s %s", method, path)
	}

	check(http.MethodPost, "/api/builds/upload", "", nil, http.StatusUnauthorized)
	check(http.MethodPost, "/api/builds/upload", "", http.Header{"Ax-Proxied": []string{"1"}}, http.StatusUnauthorized)
	check(http.MethodPost, "/api/builds/upload", "", http.Header{auth.InternalHeader: []string{"forged"}}, http.StatusUnauthorized)
	check(http.MethodPost, "/api/builds/upload", readTok, nil, http.StatusForbidden)
	check(http.MethodPost, "/api/builds/upload", deployTok, nil, http.StatusNoContent)
	check(http.MethodPost, "/api/backups", deployTok, nil, http.StatusForbidden)
	check(http.MethodPost, "/api/backups", adminTok, nil, http.StatusNoContent)
	check(http.MethodGet, "/api/metrics", readTok, nil, http.StatusNoContent)
	check(http.MethodPost, "/api/cron", readTok, nil, http.StatusForbidden)
	check(http.MethodPost, "/api/cron", deployTok, nil, http.StatusNoContent)
	// GitHub webhook and manifest callbacks verify their own signatures/state.
	check(http.MethodPost, "/api/github/webhook", "", nil, http.StatusNoContent)
	check(http.MethodGet, "/api/github/manifest/callback", "", nil, http.StatusNoContent)
}

func TestHookLevel(t *testing.T) {
	require.Equal(t, auth.LevelRead, hookLevel(http.MethodGet, "/api/metrics"))
	require.Equal(t, auth.LevelDeploy, hookLevel(http.MethodPost, "/api/builds/upload"))
	require.Equal(t, auth.LevelAdmin, hookLevel(http.MethodPost, "/api/build-images"))
	require.Equal(t, auth.LevelAdmin, hookLevel(http.MethodPost, "/api/s3-targets"))
	require.Equal(t, auth.LevelRead, hookLevel(http.MethodGet, "/api/s3-targets"))
}

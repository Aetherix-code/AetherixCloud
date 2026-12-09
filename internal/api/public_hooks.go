package api

import (
	"net/http"
	"strings"

	"github.com/aetherix/aetherixcloud/internal/auth"
)

// PublicHookGuard protects the non-Connect HTTP hooks mounted outside the
// Connect interceptor on the public listener. It also rejects the node-to-node
// trust headers, which must never be honoured on the internet-facing listener.
func PublicHookGuard(next http.Handler, authn *auth.Authenticator) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authn == nil {
			http.Error(w, "authentication unavailable", http.StatusServiceUnavailable)
			return
		}
		// Peer-trust markers are only valid on the mesh listener. Reject them
		// here even for self-authenticating callbacks so a header can never
		// become a credential.
		if r.Header.Get("Ax-Proxied") != "" || r.Header.Get(auth.InternalHeader) != "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if selfAuthenticatingHook(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		tok := auth.BearerFromHeader(r.Header.Get("Authorization"))
		if tok == "" {
			// Browser WebSocket/build-log requests pass the token in the query.
			tok = r.URL.Query().Get("token")
		}
		if tok == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, err := authn.Authenticate(r.Context(), tok)
		if err != nil || p.Kind == auth.KindOAuth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !p.Allows(hookLevel(r.Method, r.URL.Path)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// selfAuthenticatingHook lists callbacks that verify their own signature or
// single-use state (GitHub webhook and manifest callback).
func selfAuthenticatingHook(path string) bool {
	switch path {
	case "/api/github/webhook", "/api/github/manifest/callback":
		return true
	}
	return false
}

// hookLevel returns the minimum capability for one mounted hook route.
func hookLevel(method, path string) auth.Level {
	if strings.HasPrefix(path, "/aetherix.v1.") {
		rule := auth.RuleFor(path)
		if rule.Access == auth.AccessPublic || rule.Access == auth.AccessSelf {
			return auth.LevelRead
		}
		return rule.Level
	}
	switch {
	case strings.HasPrefix(path, "/api/builds/upload"),
		strings.HasPrefix(path, "/api/builds/plan"),
		strings.HasPrefix(path, "/api/builds/image"):
		return auth.LevelDeploy
	case path == "/api/build-images", strings.HasPrefix(path, "/api/build-images/"):
		return auth.LevelAdmin
	case path == "/api/build-concurrency":
		return auth.LevelAdmin
	case path == "/api/backups" || strings.HasPrefix(path, "/api/backups/"):
		if method == http.MethodGet || method == http.MethodHead {
			return auth.LevelRead
		}
		return auth.LevelAdmin
	case path == "/api/s3-targets" || strings.HasPrefix(path, "/api/s3-targets/"):
		if method == http.MethodGet || method == http.MethodHead {
			return auth.LevelRead
		}
		return auth.LevelAdmin
	case path == "/api/notifications" || strings.HasPrefix(path, "/api/notifications/"):
		if method == http.MethodGet || method == http.MethodHead {
			return auth.LevelRead
		}
		return auth.LevelAdmin
	case method == http.MethodGet || method == http.MethodHead:
		return auth.LevelRead
	}
	return auth.LevelDeploy
}

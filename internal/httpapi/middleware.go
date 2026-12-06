package httpapi

import (
	"context"
	"net/http"
	"net/url"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
)

const sessionCookie = "gsd_session"

type ctxKey struct{}

func userFrom(ctx context.Context) domain.User {
	u, _ := ctx.Value(ctxKey{}).(domain.User)
	return u
}

// requireAuth resolves the session cookie to a user or responds 401.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			problem(w, http.StatusUnauthorized, "authentication required")
			return
		}
		u, err := s.Store.UserBySession(r.Context(), auth.HashSessionToken(c.Value))
		if err != nil {
			// Unknown or expired sessions are 401; anything else is a server error.
			if isNotFound(err) {
				problem(w, http.StatusUnauthorized, "authentication required")
				return
			}
			s.fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// requireAdmin allows only org admins.
func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()).Role != domain.RoleAdmin {
			problem(w, http.StatusForbidden, "administrator access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin rejects state-changing requests whose Origin header names a
// different host. Together with SameSite=Lax session cookies this blocks CSRF.
// Requests without an Origin header (curl, server-to-server) are allowed; they
// still need a valid session.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host != r.Host {
					problem(w, http.StatusForbidden, "cross-origin request rejected")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

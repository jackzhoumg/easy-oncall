package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type ctxKey int

const userCtxKey ctxKey = 1

func (s *Server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.cfg.SessionCookieName)
		if err == nil && c.Value != "" {
			user, lookupErr := s.queries.GetUserBySessionTokenHash(r.Context(), auth.HashToken(c.Value))
			if lookupErr == nil {
				r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
			} else if !errors.Is(lookupErr, pgx.ErrNoRows) {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func currentUser(r *http.Request) (sqlc.User, bool) {
	user, ok := r.Context().Value(userCtxKey).(sqlc.User)
	return user, ok
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := currentUser(r); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := currentUser(r)
		if user.Role != "admin" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		next.ServeHTTP(w, r)
	}))
}

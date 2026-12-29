package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// ctxKey 是 request context 的私有键类型，避免和其他包的字符串键冲突。
type ctxKey int

const userCtxKey ctxKey = 1

// withSession 是会话中间件：从 cookie 取出明文 token，哈希后查库，成功则把用户放进 request context。
// 没有 cookie 或会话无效时不报错，交给后面的 requireAuth 决定是否 401。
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

// currentUser 从 request context 取出 withSession 放入的登录用户。
func currentUser(r *http.Request) (sqlc.User, bool) {
	user, ok := r.Context().Value(userCtxKey).(sqlc.User)
	return user, ok
}

// requireAuth 要求请求已经通过会话中间件识别出用户，否则返回 401。
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := currentUser(r); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAdmin 在登录之上再检查角色。配置类写操作只允许 admin，普通成员只能读和处置故障。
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

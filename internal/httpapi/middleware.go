package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// ctxKey 是 request context 的私有键类型，避免和其他包的字符串键冲突。
type ctxKey int

const userCtxKey ctxKey = 1

// withSession 是鉴权中间件：先认浏览器 cookie，没有有效会话时再认 Authorization Bearer。
// Terraform 和 Operator 没有 cookie，只能带机器令牌。Probe 也用 Bearer，但那是另一套凭证；
// 这里查不到 API 令牌时不报错，交给后面的 requireAuth 或 Probe 自己的鉴权决定是否 401。
func (s *Server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, ok, err := s.userFromCookie(r); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
			return
		} else if ok {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
			next.ServeHTTP(w, r)
			return
		}
		if user, ok, err := s.userFromBearer(r); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
			return
		} else if ok {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		}
		next.ServeHTTP(w, r)
	})
}

// userFromCookie 用会话 cookie 查登录用户。没有 cookie 或会话过期都返回 ok=false。
func (s *Server) userFromCookie(r *http.Request) (sqlc.User, bool, error) {
	c, err := r.Cookie(s.cfg.SessionCookieName)
	if err != nil || c.Value == "" {
		return sqlc.User{}, false, nil
	}
	user, lookupErr := s.queries.GetUserBySessionTokenHash(r.Context(), auth.HashToken(c.Value))
	if lookupErr == nil {
		return user, true, nil
	}
	if errors.Is(lookupErr, pgx.ErrNoRows) {
		return sqlc.User{}, false, nil
	}
	return sqlc.User{}, false, lookupErr
}

// userFromBearer 用 API 令牌查用户。Probe 的长期凭证哈希对不上 api_tokens，会当成“不是用户令牌”。
func (s *Server) userFromBearer(r *http.Request) (sqlc.User, bool, error) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(raw) < len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return sqlc.User{}, false, nil
	}
	plain := strings.TrimSpace(raw[len(prefix):])
	if plain == "" {
		return sqlc.User{}, false, nil
	}
	user, lookupErr := s.queries.GetUserByAPITokenHash(r.Context(), auth.HashToken(plain))
	if lookupErr == nil {
		return user, true, nil
	}
	if errors.Is(lookupErr, pgx.ErrNoRows) {
		return sqlc.User{}, false, nil
	}
	return sqlc.User{}, false, lookupErr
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

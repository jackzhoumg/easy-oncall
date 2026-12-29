package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// dummyPasswordHash is a bcrypt hash of a value that is never a real password.
// Unknown-username logins still compare against it so response time does not
// reveal whether the account exists.
// 用户名不存在时仍做一次 bcrypt 比较，让耗时接近真实登录，降低用户枚举风险。
var dummyPasswordHash = mustDummyPasswordHash()

// mustDummyPasswordHash 在进程启动时生成一份永不匹配真实密码的 bcrypt 哈希，供未知用户名登录时做等时比较。
func mustDummyPasswordHash() string {
	hash, err := auth.HashPassword("dummy-password-for-timing")
	if err != nil {
		panic(err)
	}
	return hash
}

// loginRequest 是登录请求。
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// userResponse 是登录成功或 /me 返回的用户摘要。
type userResponse struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	DisplayName string `json:"display_name"`
}

// handleLogin 校验用户名密码，成功后创建会话。
// cookie 只存明文 token，库里存哈希；HttpOnly 防止前端 JS 读取 cookie。
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_credentials"})
		return
	}

	// 鉴权：先按用户名查库。用户不存在时仍做一次 bcrypt，让耗时接近真实登录。
	user, err := s.queries.GetUserByUsername(r.Context(), req.Username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			auth.CheckPassword(dummyPasswordHash, req.Password)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_credentials"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_credentials"})
		return
	}
	// 强制 SSO 只限制普通成员。管理员仍可用本地密码登录，避免身份源故障时没人能改配置。
	if user.Role != "admin" {
		settings, err := s.queries.GetOIDCSettings(r.Context())
		if err == nil && settings.Enabled && settings.ForceSso {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "sso_required"})
			return
		}
	}

	if err := s.issueSession(w, r, user); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
	}

	writeJSON(w, http.StatusOK, userResponse{
		ID:          formatUUID(user.ID),
		Username:    user.Username,
		Role:        user.Role,
		DisplayName: user.DisplayName,
	})
}

// issueSession 创建服务端会话并写入 HttpOnly Cookie。本地登录和 OIDC 登录共用这一步。
func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, user sqlc.User) error {
	plain, hash, err := auth.NewToken()
	if err != nil {
		return err
	}
	expires := time.Now().Add(sessionTTLHours * time.Hour)
	if _, err := s.queries.CreateSession(r.Context(), sqlc.CreateSessionParams{
		UserID:    user.ID,
		TokenHash: hash,
		ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
	}); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.SessionCookieName,
		Value:    plain,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((sessionTTLHours * time.Hour).Seconds()),
		Expires:  expires,
	})
	return nil
}

// handleLogout 作废当前会话并清掉浏览器 Cookie。
// 没有 Cookie 也返回成功，方便前端在会话已经失效时仍能回到登录页。
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cfg.SessionCookieName); err == nil && c.Value != "" {
		if err := s.queries.DeleteSessionByTokenHash(r.Context(), auth.HashToken(c.Value)); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
			return
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
	w.WriteHeader(http.StatusNoContent)
}

// handleMe 返回当前登录用户。requireAuth 已保证 context 里有用户。
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, userResponse{
		ID:          formatUUID(user.ID),
		Username:    user.Username,
		Role:        user.Role,
		DisplayName: user.DisplayName,
	})
}

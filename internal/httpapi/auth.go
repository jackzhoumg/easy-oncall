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

	// 会话：明文 token 放 cookie，库里只存 SHA-256 哈希。
	plain, hash, err := auth.NewToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
	}

	expires := time.Now().Add(sessionTTLHours * time.Hour)
	if _, err := s.queries.CreateSession(r.Context(), sqlc.CreateSessionParams{
		UserID:    user.ID,
		TokenHash: hash,
		ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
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

	writeJSON(w, http.StatusOK, userResponse{
		ID:          formatUUID(user.ID),
		Username:    user.Username,
		Role:        user.Role,
		DisplayName: user.DisplayName,
	})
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

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// tokenRequest 是管理员创建机器令牌的请求。Name 用来区分 Terraform、Operator 等调用方。
type tokenRequest struct {
	Name string `json:"name"`
}

// tokenResponse 是令牌列表项。明文 token 只在创建响应里出现一次。
type tokenResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Token       string `json:"token,omitempty"`
	TokenSuffix string `json:"token_suffix"`
	CreatedAt   string `json:"created_at"`
}

// tokenDetail 把数据库行转成 JSON。plain 为空时不输出 token 字段。
func tokenDetail(row sqlc.ApiToken, plain string) tokenResponse {
	return tokenResponse{
		ID:          formatUUID(row.ID),
		Name:        row.Name,
		Token:       plain,
		TokenSuffix: row.TokenSuffix,
		CreatedAt:   formatTime(row.CreatedAt),
	}
}

// handleListTokens 列出当前管理员自己的机器令牌，不返回明文。
func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	rows, err := s.queries.ListAPITokens(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]tokenResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, tokenDetail(row, ""))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// handleCreateToken 生成高熵随机令牌。库里只存 SHA-256，明文只回这一次。
func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_token")
		return
	}
	user, _ := currentUser(r)
	plain, row, err := s.insertAPIToken(r.Context(), user.ID, req.Name, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, tokenDetail(row, plain))
}

// handleDeleteToken 吊销当前管理员自己的令牌。删掉后 Terraform / Operator 立刻 401。
func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	user, _ := currentUser(r)
	if err := s.queries.DeleteAPIToken(r.Context(), sqlc.DeleteAPITokenParams{ID: id, UserID: user.ID}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// BootstrapAPIToken 在设置了 EASYONCALL_API_TOKEN 时，把它登记成 admin 的机器令牌。
// 本地 compose 和 Operator 启动可以靠这个环境变量，不必先登录 UI 再复制令牌。
func (s *Server) BootstrapAPIToken(ctx context.Context) error {
	plain := strings.TrimSpace(os.Getenv("EASYONCALL_API_TOKEN"))
	if plain == "" {
		return nil
	}
	if _, err := s.queries.GetUserByAPITokenHash(ctx, auth.HashToken(plain)); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	admin, err := s.queries.GetUserByUsername(ctx, "admin")
	if err != nil {
		return err
	}
	_, _, err = s.insertAPIToken(ctx, admin.ID, "bootstrap", plain)
	return err
}

// insertAPIToken 写入令牌哈希。plain 为空时现场生成；非空时用于引导环境变量里的固定令牌。
func (s *Server) insertAPIToken(ctx context.Context, userID pgtype.UUID, name, plain string) (string, sqlc.ApiToken, error) {
	hash := ""
	if plain == "" {
		var err error
		plain, hash, err = auth.NewToken()
		if err != nil {
			return "", sqlc.ApiToken{}, err
		}
	} else {
		hash = auth.HashToken(plain)
	}
	suffix := plain
	if len(plain) > 4 {
		suffix = plain[len(plain)-4:]
	}
	row, err := s.queries.CreateAPIToken(ctx, sqlc.CreateAPITokenParams{
		UserID:      userID,
		Name:        name,
		TokenHash:   hash,
		TokenSuffix: suffix,
	})
	return plain, row, err
}

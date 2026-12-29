package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// integrationRequest 是创建/更新告警接入集成的请求。Type 只能是 webhook 或 alertmanager。
type integrationRequest struct {
	Name             string  `json:"name"`
	Type             string  `json:"type"`
	DefaultServiceID *string `json:"default_service_id"`
	Enabled          *bool   `json:"enabled"`
}

// integrationResponse 是集成的 JSON 形态。Key 只在创建时返回一次，之后只显示 KeySuffix。
type integrationResponse struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	Key              string `json:"key,omitempty"`
	KeySuffix        string `json:"key_suffix"`
	DefaultServiceID string `json:"default_service_id,omitempty"`
	Enabled          bool   `json:"enabled"`
}

// integrationDetail 组装集成响应。plainKey 为空时 JSON 里不出现 key 字段。
func integrationDetail(row sqlc.Integration, plainKey string) integrationResponse {
	resp := integrationResponse{
		ID:        formatUUID(row.ID),
		Name:      row.Name,
		Type:      row.Type,
		Key:       plainKey,
		KeySuffix: row.KeySuffix,
		Enabled:   row.Enabled,
	}
	if row.DefaultServiceID.Valid {
		resp.DefaultServiceID = formatUUID(row.DefaultServiceID)
	}
	return resp
}

// handleListIntegrations 分页列出集成，不返回明文密钥。
func (s *Server) handleListIntegrations(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountIntegrations(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListIntegrations(r.Context(), sqlc.ListIntegrationsParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]integrationResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, integrationDetail(row, ""))
	}
	writeList(w, out, page, total)
}

// handleCreateIntegration 生成接入密钥。明文 key 只在创建响应里出现一次，之后列表只显示后缀。
func (s *Server) handleCreateIntegration(w http.ResponseWriter, r *http.Request) {
	var req integrationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Type = strings.TrimSpace(req.Type)
	if req.Name == "" || (req.Type != "webhook" && req.Type != "alertmanager") {
		writeError(w, http.StatusBadRequest, "invalid_integration")
		return
	}
	defaultServiceID, err := s.parseOptionalServiceID(r, req.DefaultServiceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_service")
		return
	}
	// 生成高熵随机密钥：明文只回给调用方一次，库里只存 SHA-256 哈希。
	plain, hash, err := auth.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	row, err := s.queries.CreateIntegration(r.Context(), sqlc.CreateIntegrationParams{
		Name:             req.Name,
		Type:             req.Type,
		KeyHash:          hash,
		KeySuffix:        keySuffix(plain),
		DefaultServiceID: defaultServiceID,
		Enabled:          enabled,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, integrationDetail(row, plain))
}

// handleGetIntegration 返回单个集成，不含明文密钥。
func (s *Server) handleGetIntegration(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	row, err := s.queries.GetIntegration(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, integrationDetail(row, ""))
}

// handleUpdateIntegration 更新集成名称、默认服务和启用状态。不能改类型或轮换密钥。
func (s *Server) handleUpdateIntegration(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	existing, err := s.queries.GetIntegration(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	var req integrationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = existing.Name
	}
	defaultServiceID := existing.DefaultServiceID
	if req.DefaultServiceID != nil {
		parsed, err := s.parseOptionalServiceID(r, req.DefaultServiceID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		defaultServiceID = parsed
	}
	enabled := existing.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	row, err := s.queries.UpdateIntegration(r.Context(), sqlc.UpdateIntegrationParams{
		ID:               id,
		Name:             name,
		DefaultServiceID: defaultServiceID,
		Enabled:          enabled,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, integrationDetail(row, ""))
}

// handleDeleteIntegration 删除集成。已有告警引用时返回 409，避免历史告警变成孤儿。
func (s *Server) handleDeleteIntegration(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetIntegration(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	count, err := s.queries.CountAlertsByIntegration(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if count > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if err := s.queries.DeleteIntegration(r.Context(), id); err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseOptionalServiceID 解析可选的默认服务 ID，并确认服务存在。空值表示不绑定默认服务。
func (s *Server) parseOptionalServiceID(r *http.Request, raw *string) (pgtype.UUID, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return pgtype.UUID{}, nil
	}
	id, err := parseUUID(strings.TrimSpace(*raw))
	if err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := s.queries.GetService(r.Context(), id); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

// keySuffix 返回明文密钥末 4 位，供列表展示，避免回传完整接入密钥。
func keySuffix(plain string) string {
	if len(plain) <= 4 {
		return plain
	}
	return plain[len(plain)-4:]
}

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

type integrationRequest struct {
	Name             string  `json:"name"`
	Type             string  `json:"type"`
	DefaultServiceID *string `json:"default_service_id"`
	Enabled          *bool   `json:"enabled"`
}

type integrationResponse struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	Key              string `json:"key,omitempty"`
	KeySuffix        string `json:"key_suffix"`
	DefaultServiceID string `json:"default_service_id,omitempty"`
	Enabled          bool   `json:"enabled"`
}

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

func keySuffix(plain string) string {
	if len(plain) <= 4 {
		return plain
	}
	return plain[len(plain)-4:]
}

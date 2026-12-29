package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/alert"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// inhibitionRequest 是创建/更新抑制规则的请求。
// source_matchers 匹配正在发生的源故障，target_matchers 匹配要被盖住的目标告警。
type inhibitionRequest struct {
	Name           string            `json:"name"`
	SourceMatchers map[string]string `json:"source_matchers"`
	TargetMatchers map[string]string `json:"target_matchers"`
	EqualLabels    []string          `json:"equal_labels"`
	Enabled        *bool             `json:"enabled"`
}

// inhibitionResponse 是抑制规则的 JSON 形态。
type inhibitionResponse struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	SourceMatchers map[string]string `json:"source_matchers"`
	TargetMatchers map[string]string `json:"target_matchers"`
	EqualLabels    []string          `json:"equal_labels"`
	Enabled        bool              `json:"enabled"`
}

func inhibitionDetail(row sqlc.InhibitionRule) inhibitionResponse {
	return inhibitionResponse{
		ID:             formatUUID(row.ID),
		Name:           row.Name,
		SourceMatchers: decodeStringMap(row.SourceMatchers),
		TargetMatchers: decodeStringMap(row.TargetMatchers),
		EqualLabels:    append([]string{}, row.EqualLabels...),
		Enabled:        row.Enabled,
	}
}

func decodeStringMap(raw []byte) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		return map[string]string{}
	}
	return out
}

func encodeStringMap(in map[string]string) []byte {
	if in == nil {
		in = map[string]string{}
	}
	raw, _ := json.Marshal(in)
	return raw
}

// handleListInhibitionRules 分页列出抑制规则。
func (s *Server) handleListInhibitionRules(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountInhibitionRules(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListInhibitionRules(r.Context(), sqlc.ListInhibitionRulesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]inhibitionResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, inhibitionDetail(row))
	}
	writeList(w, out, page, total)
}

// handleCreateInhibitionRule 创建抑制规则，并立刻作用到已打开故障。
func (s *Server) handleCreateInhibitionRule(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeInhibition(w, r)
	if !ok {
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	row, err := s.queries.CreateInhibitionRule(r.Context(), sqlc.CreateInhibitionRuleParams{
		Name:           req.Name,
		SourceMatchers: encodeStringMap(req.SourceMatchers),
		TargetMatchers: encodeStringMap(req.TargetMatchers),
		EqualLabels:    req.EqualLabels,
		Enabled:        enabled,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.applyInhibitionChange(r); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, inhibitionDetail(row))
}

func (s *Server) handleGetInhibitionRule(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	row, err := s.queries.GetInhibitionRule(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, inhibitionDetail(row))
}

func (s *Server) handleUpdateInhibitionRule(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	req, ok := decodeInhibition(w, r)
	if !ok {
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	row, err := s.queries.UpdateInhibitionRule(r.Context(), sqlc.UpdateInhibitionRuleParams{
		ID:             id,
		Name:           req.Name,
		SourceMatchers: encodeStringMap(req.SourceMatchers),
		TargetMatchers: encodeStringMap(req.TargetMatchers),
		EqualLabels:    req.EqualLabels,
		Enabled:        enabled,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.applyInhibitionChange(r); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, inhibitionDetail(row))
}

func (s *Server) handleDeleteInhibitionRule(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetInhibitionRule(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.queries.DeleteInhibitionRule(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.applyInhibitionChange(r); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeInhibition(w http.ResponseWriter, r *http.Request) (inhibitionRequest, bool) {
	var req inhibitionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return req, false
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_inhibition")
		return req, false
	}
	if req.SourceMatchers == nil {
		req.SourceMatchers = map[string]string{}
	}
	if req.TargetMatchers == nil {
		req.TargetMatchers = map[string]string{}
	}
	if req.EqualLabels == nil {
		req.EqualLabels = []string{}
	}
	return req, true
}

// applyInhibitionChange 规则变更后立刻抑制或解除抑制，并同步 IM 卡片。
func (s *Server) applyInhibitionChange(r *http.Request) error {
	before := s.suppressedIncidentIDs(r)
	if err := alert.ApplyInhibitionRules(r.Context(), s.db); err != nil {
		return err
	}
	s.syncNewlySuppressedIncidents(r, before)
	return s.escalate.MaybeStartOpen(r.Context())
}

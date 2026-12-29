package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// kbRequest 是知识库文章的创建/更新请求。Matchers 为空表示该服务下全部故障都推荐这篇。
type kbRequest struct {
	Title     string            `json:"title"`
	Body      string            `json:"body"`
	ServiceID *string           `json:"service_id"`
	Matchers  map[string]string `json:"matchers"`
}

type kbResponse struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	Body      string            `json:"body"`
	ServiceID string            `json:"service_id,omitempty"`
	Matchers  map[string]string `json:"matchers"`
}

func kbDetail(row sqlc.KbArticle) kbResponse {
	resp := kbResponse{
		ID:       formatUUID(row.ID),
		Title:    row.Title,
		Body:     row.Body,
		Matchers: decodeStringMap(row.Matchers),
	}
	if row.ServiceID.Valid {
		resp.ServiceID = formatUUID(row.ServiceID)
	}
	return resp
}

func (s *Server) handleListKBArticles(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountKBArticles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListKBArticles(r.Context(), sqlc.ListKBArticlesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]kbResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, kbDetail(row))
	}
	writeList(w, out, page, total)
}

func (s *Server) handleCreateKBArticle(w http.ResponseWriter, r *http.Request) {
	req, serviceID, ok := decodeKB(w, r)
	if !ok {
		return
	}
	row, err := s.queries.CreateKBArticle(r.Context(), sqlc.CreateKBArticleParams{
		Title:     req.Title,
		Body:      req.Body,
		ServiceID: serviceID,
		Matchers:  encodeStringMap(req.Matchers),
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, kbDetail(row))
}

func (s *Server) handleGetKBArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	row, err := s.queries.GetKBArticle(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, kbDetail(row))
}

func (s *Server) handleUpdateKBArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	req, serviceID, ok := decodeKB(w, r)
	if !ok {
		return
	}
	row, err := s.queries.UpdateKBArticle(r.Context(), sqlc.UpdateKBArticleParams{
		ID:        id,
		Title:     req.Title,
		Body:      req.Body,
		ServiceID: serviceID,
		Matchers:  encodeStringMap(req.Matchers),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, kbDetail(row))
}

func (s *Server) handleDeleteKBArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetKBArticle(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.queries.DeleteKBArticle(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recommendKB 按服务和标签给故障挑出匹配的知识库文章。规则匹配是精确相等，不做全文搜索。
func (s *Server) recommendKB(r *http.Request, inc sqlc.Incident, alerts []sqlc.Alert) []kbResponse {
	rows, err := s.queries.ListAllKBArticles(r.Context())
	if err != nil {
		return []kbResponse{}
	}
	labels := map[string]string{}
	if inc.AlertName.Valid {
		labels["alertname"] = inc.AlertName.String
	}
	labels["severity"] = inc.Severity
	labels["title"] = inc.Title
	if svc, err := s.queries.GetService(r.Context(), inc.ServiceID); err == nil {
		labels["service"] = svc.Name
	}
	for _, item := range alerts {
		for key, value := range decodeStringMap(item.Labels) {
			labels[key] = value
		}
	}
	out := make([]kbResponse, 0)
	for _, row := range rows {
		if row.ServiceID.Valid && row.ServiceID != inc.ServiceID {
			continue
		}
		if !kbMatchersMatch(row.Matchers, labels) {
			continue
		}
		out = append(out, kbDetail(row))
	}
	return out
}

func kbMatchersMatch(raw []byte, labels map[string]string) bool {
	matchers := decodeStringMap(raw)
	for key, want := range matchers {
		if labels[key] != want {
			return false
		}
	}
	return true
}

func decodeKB(w http.ResponseWriter, r *http.Request) (kbRequest, pgtype.UUID, bool) {
	var req kbRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return req, pgtype.UUID{}, false
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Body = strings.TrimSpace(req.Body)
	if req.Title == "" || req.Body == "" {
		writeError(w, http.StatusBadRequest, "invalid_kb_article")
		return req, pgtype.UUID{}, false
	}
	if req.Matchers == nil {
		req.Matchers = map[string]string{}
	}
	var serviceID pgtype.UUID
	if req.ServiceID != nil && strings.TrimSpace(*req.ServiceID) != "" {
		id, err := parseUUID(strings.TrimSpace(*req.ServiceID))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return req, pgtype.UUID{}, false
		}
		serviceID = id
	}
	return req, serviceID, true
}

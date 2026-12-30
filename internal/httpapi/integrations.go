package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/ingest"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type integrationMatcher struct {
	Key   string `json:"key"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

type integrationRouteRequest struct {
	Priority  int32                `json:"priority"`
	Matchers  []integrationMatcher `json:"matchers"`
	ServiceID string               `json:"service_id"`
}

type integrationRouteResponse struct {
	ID        string               `json:"id"`
	Priority  int32                `json:"priority"`
	Matchers  []integrationMatcher `json:"matchers"`
	ServiceID string               `json:"service_id"`
}

// integrationRequest 是创建/更新告警接入集成的请求。
type integrationRequest struct {
	Name                string                    `json:"name"`
	Type                string                    `json:"type"`
	Source              string                    `json:"source"`
	DefaultServiceID    *string                   `json:"default_service_id"`
	Enabled             *bool                     `json:"enabled"`
	NoEventAfterSeconds *int32                    `json:"no_event_after_seconds"`
	ExtraLabels         map[string]string         `json:"extra_labels"`
	FieldMapping        map[string]string         `json:"field_mapping"`
	DropMatchers        []integrationMatcher      `json:"drop_matchers"`
	Routes              []integrationRouteRequest `json:"routes"`
}

// integrationResponse 是集成的 JSON 形态。Key 只在创建时返回一次，之后只显示 KeySuffix。
type integrationResponse struct {
	ID                  string                     `json:"id"`
	Name                string                     `json:"name"`
	Type                string                     `json:"type"`
	Source              string                     `json:"source"`
	Key                 string                     `json:"key,omitempty"`
	KeySuffix           string                     `json:"key_suffix"`
	DefaultServiceID    string                     `json:"default_service_id,omitempty"`
	Enabled             bool                       `json:"enabled"`
	LastEventAt         string                     `json:"last_event_at,omitempty"`
	FirstEventAt        string                     `json:"first_event_at,omitempty"`
	NoEventAfterSeconds int32                      `json:"no_event_after_seconds"`
	ExtraLabels         map[string]string          `json:"extra_labels"`
	FieldMapping        map[string]string          `json:"field_mapping"`
	DropMatchers        []integrationMatcher       `json:"drop_matchers"`
	Routes              []integrationRouteResponse `json:"routes,omitempty"`
	IngestPath          string                     `json:"ingest_path"`
	WaitingFirstEvent   bool                       `json:"waiting_first_event"`
}

func integrationDetail(row sqlc.Integration, plainKey string) integrationResponse {
	resp := integrationResponse{
		ID:                  formatUUID(row.ID),
		Name:                row.Name,
		Type:                row.Type,
		Source:              row.Source,
		Key:                 plainKey,
		KeySuffix:           row.KeySuffix,
		Enabled:             row.Enabled,
		NoEventAfterSeconds: row.NoEventAfterSeconds,
		ExtraLabels:         decodeLabelMap(row.ExtraLabels),
		FieldMapping:        decodeLabelMap(row.FieldMapping),
		DropMatchers:        decodeMatchers(row.DropMatchers),
		IngestPath:          ingestPath(row),
		WaitingFirstEvent:   !row.FirstEventAt.Valid,
	}
	if row.Source == "" {
		resp.Source = row.Type
	}
	if row.DefaultServiceID.Valid {
		resp.DefaultServiceID = formatUUID(row.DefaultServiceID)
	}
	if row.LastEventAt.Valid {
		resp.LastEventAt = formatTime(row.LastEventAt)
	}
	if row.FirstEventAt.Valid {
		resp.FirstEventAt = formatTime(row.FirstEventAt)
	}
	return resp
}

func ingestPath(row sqlc.Integration) string {
	if row.Type == "alertmanager" {
		return "/api/v1/alertmanager"
	}
	return "/api/v1/webhook"
}

func decodeLabelMap(raw []byte) map[string]string {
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

func decodeMatchers(raw []byte) []integrationMatcher {
	matchers, err := ingest.ParseMatchers(raw)
	if err != nil || matchers == nil {
		return []integrationMatcher{}
	}
	out := make([]integrationMatcher, 0, len(matchers))
	for _, item := range matchers {
		out = append(out, integrationMatcher{Key: item.Key, Op: item.Op, Value: item.Value})
	}
	return out
}

func encodeJSON(v any, fallback string) []byte {
	if v == nil {
		return []byte(fallback)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return []byte(fallback)
	}
	return raw
}

func normalizeSource(source, typ string) (string, string, bool) {
	source = strings.TrimSpace(source)
	typ = strings.TrimSpace(typ)
	if source == "" {
		source = typ
	}
	switch source {
	case "alertmanager":
		return "alertmanager", "alertmanager", true
	case "webhook", "nightingale", "zabbix":
		return source, "webhook", true
	default:
		return "", "", false
	}
}

func (s *Server) integrationWithRoutes(r *http.Request, row sqlc.Integration, plainKey string) (integrationResponse, error) {
	resp := integrationDetail(row, plainKey)
	routes, err := s.queries.ListIntegrationRoutes(r.Context(), row.ID)
	if err != nil {
		return integrationResponse{}, err
	}
	resp.Routes = make([]integrationRouteResponse, 0, len(routes))
	for _, route := range routes {
		resp.Routes = append(resp.Routes, integrationRouteResponse{
			ID:        formatUUID(route.ID),
			Priority:  route.Priority,
			Matchers:  decodeMatchers(route.Matchers),
			ServiceID: formatUUID(route.ServiceID),
		})
	}
	return resp, nil
}

func (s *Server) replaceIntegrationRoutes(r *http.Request, integrationID pgtype.UUID, routes []integrationRouteRequest) error {
	params := make([]sqlc.CreateIntegrationRouteParams, 0, len(routes))
	for _, route := range routes {
		serviceID, err := parseUUID(strings.TrimSpace(route.ServiceID))
		if err != nil {
			return err
		}
		if _, err := s.queries.GetService(r.Context(), serviceID); err != nil {
			return err
		}
		params = append(params, sqlc.CreateIntegrationRouteParams{
			IntegrationID: integrationID,
			Priority:      route.Priority,
			Matchers:      encodeJSON(route.Matchers, "[]"),
			ServiceID:     serviceID,
		})
	}
	return s.withTx(r.Context(), func(q *sqlc.Queries) error {
		if err := q.DeleteIntegrationRoutes(r.Context(), integrationID); err != nil {
			return err
		}
		for _, item := range params {
			if _, err := q.CreateIntegrationRoute(r.Context(), item); err != nil {
				return err
			}
		}
		return nil
	})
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
		item, itemErr := s.integrationWithRoutes(r, row, "")
		if itemErr != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		out = append(out, item)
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
	source, typ, ok := normalizeSource(req.Source, req.Type)
	if req.Name == "" || !ok {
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
		Type:             typ,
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
	noEvent := int32(0)
	if req.NoEventAfterSeconds != nil && *req.NoEventAfterSeconds > 0 {
		noEvent = *req.NoEventAfterSeconds
	}
	row, err = s.queries.UpdateIntegrationPipeline(r.Context(), sqlc.UpdateIntegrationPipelineParams{
		ID:                  row.ID,
		Name:                row.Name,
		DefaultServiceID:    row.DefaultServiceID,
		Enabled:             row.Enabled,
		Source:              source,
		NoEventAfterSeconds: noEvent,
		ExtraLabels:         encodeJSON(req.ExtraLabels, "{}"),
		FieldMapping:        encodeJSON(req.FieldMapping, "{}"),
		DropMatchers:        encodeJSON(req.DropMatchers, "[]"),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if req.Routes != nil {
		if err := s.replaceIntegrationRoutes(r, row.ID, req.Routes); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_route")
			return
		}
	}
	resp, err := s.integrationWithRoutes(r, row, plain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, resp)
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
	resp, err := s.integrationWithRoutes(r, row, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleUpdateIntegration 更新集成名称、默认服务、管道配置和启用状态。不能改类型或轮换密钥。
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
	source := existing.Source
	if source == "" {
		source = existing.Type
	}
	noEvent := existing.NoEventAfterSeconds
	if req.NoEventAfterSeconds != nil {
		noEvent = *req.NoEventAfterSeconds
		if noEvent < 0 {
			noEvent = 0
		}
	}
	extra := existing.ExtraLabels
	if req.ExtraLabels != nil {
		extra = encodeJSON(req.ExtraLabels, "{}")
	}
	mapping := existing.FieldMapping
	if req.FieldMapping != nil {
		mapping = encodeJSON(req.FieldMapping, "{}")
	}
	drop := existing.DropMatchers
	if req.DropMatchers != nil {
		drop = encodeJSON(req.DropMatchers, "[]")
	}
	row, err := s.queries.UpdateIntegrationPipeline(r.Context(), sqlc.UpdateIntegrationPipelineParams{
		ID:                  id,
		Name:                name,
		DefaultServiceID:    defaultServiceID,
		Enabled:             enabled,
		Source:              source,
		NoEventAfterSeconds: noEvent,
		ExtraLabels:         extra,
		FieldMapping:        mapping,
		DropMatchers:        drop,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if req.Routes != nil {
		if err := s.replaceIntegrationRoutes(r, row.ID, req.Routes); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_route")
			return
		}
	}
	resp, err := s.integrationWithRoutes(r, row, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleTestIntegration 由管理员在控制台发一条接入测试事件。
// 明文密钥只在创建时出现，所以测试走内部入库，不再要求前端拿着完整密钥去调 webhook。
func (s *Server) handleTestIntegration(w http.ResponseWriter, r *http.Request) {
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
	if !row.Enabled {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "集成已停用"})
		return
	}
	payload, wantType := integrationTestPayload(row)
	events, err := normalizeIngestEvents(row, payload, wantType)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "测试事件无法识别"})
		return
	}
	accepted := 0
	for _, ev := range events {
		dropped, persistErr := s.persistAlert(r, row, ev, wantType)
		if persistErr != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if !dropped {
			accepted++
		}
	}
	if err := s.noteIntegrationEvent(r.Context(), row); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if accepted == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "测试事件被丢弃规则过滤"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accepted": accepted})
}

// integrationTestPayload 按接入类型构造一条可识别的测试告警，标题标明是接入测试。
func integrationTestPayload(row sqlc.Integration) (any, string) {
	eventID := fmt.Sprintf("easy-oncall-test-%d", time.Now().UnixNano())
	title := "接入测试：" + row.Name
	switch row.Source {
	case "nightingale":
		return map[string]any{
			"rule_name":    title,
			"severity":     2,
			"is_recovered": false,
			"id":           eventID,
			"tags_map":     map[string]any{},
		}, "webhook"
	case "zabbix":
		return map[string]any{
			"alert_subject":   title,
			"event_nseverity": "2",
			"event_value":     "1",
			"event_id":        eventID,
		}, "webhook"
	}
	if row.Type == "alertmanager" {
		return map[string]any{
			"alerts": []map[string]any{{
				"status":   "firing",
				"event_id": eventID,
				"labels": map[string]any{
					"alertname": title,
					"severity":  "warning",
				},
			}},
		}, "alertmanager"
	}
	return map[string]any{
		"title":    title,
		"severity": "P2",
		"status":   "firing",
		"event_id": eventID,
	}, "webhook"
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

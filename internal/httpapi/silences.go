package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/alert"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// silenceRequest 是创建/更新静默窗口的请求。Matchers 为空表示匹配该范围内全部告警。
type silenceRequest struct {
	ServiceID *string           `json:"service_id"`
	Matchers  map[string]string `json:"matchers"`
	StartsAt  string            `json:"starts_at"`
	EndsAt    string            `json:"ends_at"`
	Comment   string            `json:"comment"`
}

// silenceResponse 是静默窗口的 JSON 形态。
type silenceResponse struct {
	ID        string            `json:"id"`
	ServiceID string            `json:"service_id,omitempty"`
	Matchers  map[string]string `json:"matchers"`
	StartsAt  string            `json:"starts_at"`
	EndsAt    string            `json:"ends_at"`
	CreatedBy string            `json:"created_by"`
	Comment   string            `json:"comment"`
}

// silenceDetail 把静默行转成 API 响应，并把 matchers JSON 解成 map。
func silenceDetail(row sqlc.Silence) silenceResponse {
	matchers := map[string]string{}
	if len(row.Matchers) > 0 {
		_ = json.Unmarshal(row.Matchers, &matchers)
	}
	if matchers == nil {
		matchers = map[string]string{}
	}
	resp := silenceResponse{
		ID:        formatUUID(row.ID),
		Matchers:  matchers,
		StartsAt:  formatTime(row.StartsAt),
		EndsAt:    formatTime(row.EndsAt),
		CreatedBy: formatUUID(row.CreatedBy),
		Comment:   row.Comment,
	}
	if row.ServiceID.Valid {
		resp.ServiceID = formatUUID(row.ServiceID)
	}
	return resp
}

// handleListSilences 分页列出静默窗口。
func (s *Server) handleListSilences(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountSilences(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListSilences(r.Context(), sqlc.ListSilencesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]silenceResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, silenceDetail(row))
	}
	writeList(w, out, page, total)
}

// handleCreateSilence 创建静默窗口，并立刻把匹配的打开故障打成 Suppressed。
// 同时入队 lift_silence 任务，到期后由 worker 解除抑制。
func (s *Server) handleCreateSilence(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	req, serviceID, matchers, startsAt, endsAt, ok := s.decodeSilence(w, r, true)
	if !ok {
		return
	}
	row, err := s.queries.CreateSilence(r.Context(), sqlc.CreateSilenceParams{
		ServiceID: serviceID,
		Matchers:  matchers,
		StartsAt:  startsAt,
		EndsAt:    endsAt,
		CreatedBy: user.ID,
		Comment:   req.Comment,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	// 入队 lift_silence，到期后 worker 解除抑制。
	if err := s.enqueueLiftSilence(r, row); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	before := s.suppressedIncidentIDs(r)
	// 立刻把匹配的打开故障打成 Suppressed，不必等下一条告警进来。
	if err := alert.ApplyActiveSilences(r.Context(), s.db); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	s.syncNewlySuppressedIncidents(r, before)
	writeJSON(w, http.StatusCreated, silenceDetail(row))
}

// syncNewlySuppressedIncidents 对新被静默的故障取消未执行通知，并刷新 IM 卡片。
func (s *Server) syncNewlySuppressedIncidents(r *http.Request, before map[string]struct{}) {
	rows, err := s.queries.ListSuppressedIncidents(r.Context())
	if err != nil {
		return
	}
	for _, inc := range rows {
		id := formatUUID(inc.ID)
		if _, ok := before[id]; ok {
			continue
		}
		if s.escalate != nil {
			_ = s.escalate.CancelSuppressedNotifyWork(r.Context(), id)
		}
		if s.sender != nil {
			_ = s.sender.SyncIncident(r.Context(), id)
		}
	}
}

// handleGetSilence 返回单个静默窗口。
func (s *Server) handleGetSilence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	row, err := s.queries.GetSilence(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, silenceDetail(row))
}

// handleUpdateSilence 更新静默窗口。结束后重新评估抑制，并给解除静默的故障补启动升级。
func (s *Server) handleUpdateSilence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	existing, err := s.queries.GetSilence(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	req, serviceID, matchers, startsAt, endsAt, ok := s.decodeSilence(w, r, false)
	if !ok {
		return
	}
	if req.ServiceID == nil {
		serviceID = existing.ServiceID
	}
	if req.Matchers == nil {
		matchers = existing.Matchers
	}
	if strings.TrimSpace(req.StartsAt) == "" {
		startsAt = existing.StartsAt
	}
	if strings.TrimSpace(req.EndsAt) == "" {
		endsAt = existing.EndsAt
	}
	comment := existing.Comment
	if req.Comment != "" {
		comment = req.Comment
	}
	if startsAt.Time.After(endsAt.Time) {
		writeError(w, http.StatusBadRequest, "invalid_silence")
		return
	}
	row, err := s.queries.UpdateSilence(r.Context(), sqlc.UpdateSilenceParams{
		ID:        id,
		ServiceID: serviceID,
		Matchers:  matchers,
		StartsAt:  startsAt,
		EndsAt:    endsAt,
		Comment:   comment,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	// 结束时间可能被改，重新按 unique key 覆盖 lift_silence 任务。
	if err := s.enqueueLiftSilence(r, row); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	before := s.suppressedIncidentIDs(r)
	// 窗口缩短或匹配条件变化后，立刻解除不再命中的抑制。
	if err := alert.LiftExpiredSuppressions(r.Context(), s.db); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	s.syncLiftedIncidents(r, before)
	if err := s.escalate.MaybeStartOpen(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, silenceDetail(row))
}

// enqueueLiftSilence 用 unique key lift_silence:<id> 入队到期任务。同一静默只会有一条待执行任务。
func (s *Server) enqueueLiftSilence(r *http.Request, silence sqlc.Silence) error {
	payload, err := json.Marshal(map[string]string{"silence_id": formatUUID(silence.ID)})
	if err != nil {
		return err
	}
	_, err = s.queries.UpsertJob(r.Context(), sqlc.UpsertJobParams{
		Kind:      "lift_silence",
		Payload:   payload,
		RunAt:     silence.EndsAt,
		UniqueKey: pgtype.Text{String: "lift_silence:" + formatUUID(silence.ID), Valid: true},
	})
	return err
}

// handleDeleteSilence 删除静默窗口，并立刻解除不再被其他静默覆盖的故障。
func (s *Server) handleDeleteSilence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetSilence(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.queries.DeleteSilence(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	before := s.suppressedIncidentIDs(r)
	if err := alert.LiftExpiredSuppressions(r.Context(), s.db); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	s.syncLiftedIncidents(r, before)
	if err := s.escalate.MaybeStartOpen(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// suppressedIncidentIDs 拍一张当前被静默故障的快照，用于对比操作前后哪些故障状态变了。
func (s *Server) suppressedIncidentIDs(r *http.Request) map[string]struct{} {
	out := map[string]struct{}{}
	rows, err := s.queries.ListSuppressedIncidents(r.Context())
	if err != nil {
		return out
	}
	for _, inc := range rows {
		out[formatUUID(inc.ID)] = struct{}{}
	}
	return out
}

// syncLiftedIncidents 对解除静默的故障同步 IM 卡片。
func (s *Server) syncLiftedIncidents(r *http.Request, before map[string]struct{}) {
	if s.sender == nil {
		return
	}
	for id := range before {
		parsed, err := parseUUID(id)
		if err != nil {
			continue
		}
		inc, err := s.queries.GetIncident(r.Context(), parsed)
		if err != nil {
			continue
		}
		if inc.Status != "Suppressed" {
			_ = s.sender.SyncIncident(r.Context(), id)
		}
	}
}

// decodeSilence 解析静默请求。创建时要求 starts_at < ends_at；更新时允许部分字段留空。
func (s *Server) decodeSilence(w http.ResponseWriter, r *http.Request, creating bool) (silenceRequest, pgtype.UUID, []byte, pgtype.Timestamptz, pgtype.Timestamptz, bool) {
	var req silenceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return req, pgtype.UUID{}, nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false
	}
	serviceID, err := s.parseOptionalServiceID(r, req.ServiceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_service")
		return req, pgtype.UUID{}, nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false
	}
	matchers := req.Matchers
	if matchers == nil {
		matchers = map[string]string{}
	}
	raw, err := json.Marshal(matchers)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_silence")
		return req, pgtype.UUID{}, nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false
	}
	var startsAt, endsAt pgtype.Timestamptz
	if creating || strings.TrimSpace(req.StartsAt) != "" {
		startsAt, err = parseTime(req.StartsAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_silence")
			return req, pgtype.UUID{}, nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false
		}
	}
	if creating || strings.TrimSpace(req.EndsAt) != "" {
		endsAt, err = parseTime(req.EndsAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_silence")
			return req, pgtype.UUID{}, nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false
		}
	}
	if creating && (startsAt.Time.IsZero() || endsAt.Time.IsZero() || !startsAt.Time.Before(endsAt.Time)) {
		writeError(w, http.StatusBadRequest, "invalid_silence")
		return req, pgtype.UUID{}, nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false
	}
	return req, serviceID, raw, startsAt, endsAt, true
}

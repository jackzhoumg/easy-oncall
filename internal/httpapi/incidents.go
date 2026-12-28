package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/incident"
	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type incidentResponse struct {
	ID               string `json:"id"`
	ServiceID        string `json:"service_id"`
	Fingerprint      string `json:"fingerprint"`
	AlertName        string `json:"alert_name,omitempty"`
	Title            string `json:"title"`
	Severity         string `json:"severity"`
	Status           string `json:"status"`
	AssigneeID       string `json:"assignee_id,omitempty"`
	AcknowledgedAt   string `json:"acknowledged_at,omitempty"`
	ResolvedAt       string `json:"resolved_at,omitempty"`
	SnoozedUntil     string `json:"snoozed_until,omitempty"`
	MonitorRecovered bool   `json:"monitor_recovered"`
	ResolveReason    string `json:"resolve_reason,omitempty"`
	OccurrenceCount  int32  `json:"occurrence_count"`
	Version          int32  `json:"version"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
	Unclaimed        bool   `json:"unclaimed"`
	NoNotifyTarget   bool   `json:"no_notify_target"`
}

type incidentEventResponse struct {
	ID        string          `json:"id"`
	ActorID   string          `json:"actor_id,omitempty"`
	Source    string          `json:"source"`
	Action    string          `json:"action"`
	Detail    json.RawMessage `json:"detail"`
	CreatedAt string          `json:"created_at"`
}

type incidentAlertResponse struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	Status      string `json:"status"`
}

type incidentDetailResponse struct {
	incidentResponse
	Events []incidentEventResponse `json:"events"`
	Alerts []incidentAlertResponse `json:"alerts"`
}

type createIncidentRequest struct {
	ServiceID      string `json:"service_id"`
	Title          string `json:"title"`
	Severity       string `json:"severity"`
	IdempotencyKey string `json:"idempotency_key"`
}

type incidentActionRequest struct {
	Version         int    `json:"version"`
	DurationMinutes int    `json:"duration_minutes"`
	AssigneeID      string `json:"assignee_id"`
	ScheduleID      string `json:"schedule_id"`
}

type commentRequest struct {
	Body string `json:"body"`
}

func incidentDetail(row sqlc.Incident) incidentResponse {
	resp := incidentResponse{
		ID:               formatUUID(row.ID),
		ServiceID:        formatUUID(row.ServiceID),
		Fingerprint:      row.Fingerprint,
		Title:            row.Title,
		Severity:         row.Severity,
		Status:           row.Status,
		MonitorRecovered: row.MonitorRecovered,
		OccurrenceCount:  row.OccurrenceCount,
		Version:          row.Version,
		CreatedAt:        formatTime(row.CreatedAt),
		UpdatedAt:        formatTime(row.UpdatedAt),
	}
	if row.AlertName.Valid {
		resp.AlertName = row.AlertName.String
	}
	if row.AssigneeID.Valid {
		resp.AssigneeID = formatUUID(row.AssigneeID)
	}
	if row.AcknowledgedAt.Valid {
		resp.AcknowledgedAt = formatTime(row.AcknowledgedAt)
	}
	if row.ResolvedAt.Valid {
		resp.ResolvedAt = formatTime(row.ResolvedAt)
	}
	if row.SnoozedUntil.Valid {
		resp.SnoozedUntil = formatTime(row.SnoozedUntil)
	}
	if row.ResolveReason.Valid {
		resp.ResolveReason = row.ResolveReason.String
	}
	return resp
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	filters, ok := parseIncidentFilters(w, r)
	if !ok {
		return
	}
	total, err := s.queries.CountIncidents(r.Context(), sqlc.CountIncidentsParams{
		ServiceID: filters.ServiceID,
		Severity:  filters.Severity,
		Status:    filters.Status,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListIncidents(r.Context(), sqlc.ListIncidentsParams{
		ServiceID:   filters.ServiceID,
		Severity:    filters.Severity,
		Status:      filters.Status,
		LimitCount:  page.Limit,
		OffsetCount: page.Offset,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]incidentResponse, 0, len(rows))
	for _, row := range rows {
		item := incidentDetail(row)
		s.attachIncidentFlags(r, row, &item)
		out = append(out, item)
	}
	writeList(w, out, page, total)
}

func (s *Server) handleGetIncident(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	row, err := s.queries.GetIncident(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	events, err := s.queries.ListIncidentEvents(r.Context(), row.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	alerts, err := s.queries.ListAlertsByIncident(r.Context(), row.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	detail := incidentDetail(row)
	s.attachIncidentFlagsFromEvents(row, events, &detail)
	writeJSON(w, http.StatusOK, incidentDetailResponse{
		incidentResponse: detail,
		Events:           incidentEventsDetail(events),
		Alerts:           incidentAlertsDetail(alerts),
	})
}

func (s *Server) attachIncidentFlags(r *http.Request, row sqlc.Incident, resp *incidentResponse) {
	events, err := s.queries.ListIncidentEvents(r.Context(), row.ID)
	if err != nil {
		return
	}
	s.attachIncidentFlagsFromEvents(row, events, resp)
}

func (s *Server) attachIncidentFlagsFromEvents(row sqlc.Incident, events []sqlc.IncidentEvent, resp *incidentResponse) {
	if row.Status != "Triggered" {
		return
	}
	for _, event := range events {
		if event.Action == "escalation_exhausted" {
			resp.Unclaimed = true
		}
		if event.Action == "no_notify_target" {
			resp.NoNotifyTarget = true
		}
	}
}

func (s *Server) handleCreateIncident(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	var req createIncidentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.ServiceID == "" || req.Title == "" {
		writeError(w, http.StatusBadRequest, "invalid_incident")
		return
	}
	severity := req.Severity
	if severity == "" {
		severity = "P3"
	}
	if severity != "P1" && severity != "P2" && severity != "P3" {
		writeError(w, http.StatusBadRequest, "invalid_incident")
		return
	}
	serviceID, err := parseUUID(req.ServiceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_service")
		return
	}
	if _, err := s.queries.GetService(r.Context(), serviceID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	if idempotencyKey != "" {
		existing, err := s.queries.GetIncidentByFingerprint(r.Context(), "manual-idem-"+idempotencyKey)
		if err == nil {
			_ = s.escalate.MaybeStart(r.Context(), formatUUID(existing.ID))
			writeJSON(w, http.StatusOK, incidentDetail(existing))
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}

	fingerprint, err := manualFingerprint()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if idempotencyKey != "" {
		fingerprint = "manual-idem-" + idempotencyKey
	}
	now := time.Now().UTC()
	ts := pgtype.Timestamptz{Time: now, Valid: true}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	if idempotencyKey != "" {
		existing, err := q.GetIncidentByFingerprint(r.Context(), fingerprint)
		if err == nil {
			if err := tx.Commit(r.Context()); err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error")
				return
			}
			_ = s.escalate.MaybeStart(r.Context(), formatUUID(existing.ID))
			writeJSON(w, http.StatusOK, incidentDetail(existing))
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}

	row, err := q.CreateIncident(r.Context(), sqlc.CreateIncidentParams{
		ServiceID:       serviceID,
		Fingerprint:     fingerprint,
		AlertName:       pgtype.Text{},
		Title:           req.Title,
		Severity:        severity,
		Status:          "Triggered",
		OccurrenceCount: 1,
		CreatedAt:       ts,
		UpdatedAt:       ts,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := writeIncidentEvent(r, q, row.ID, user.ID, "create", map[string]any{
		"title":    req.Title,
		"severity": severity,
		"manual":   true,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	_ = s.escalate.MaybeStart(r.Context(), formatUUID(row.ID))
	writeJSON(w, http.StatusCreated, incidentDetail(row))
}

func (s *Server) handleAckIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "ack")
}

func (s *Server) handleUnackIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "unack")
}

func (s *Server) handleSnoozeIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "snooze")
}

func (s *Server) handleReassignIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "reassign")
}

func (s *Server) handleResolveIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "resolve")
}

func (s *Server) handleIncidentAction(w http.ResponseWriter, r *http.Request, actionType string) {
	user, _ := currentUser(r)
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req incidentActionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	s.applyIncidentAction(w, r, formatUUID(id), actionType, "ui", user, req)
}

func imActionSource(source string) bool {
	return source == "wecom" || source == "feishu"
}

func (s *Server) writeActionError(w http.ResponseWriter, r *http.Request, source string, status int, code, imMessage string) {
	if imActionSource(source) {
		s.writeIMCallbackResult(w, r, source, false, imMessage)
		return
	}
	writeError(w, status, code)
}

func (s *Server) writeActionSuccess(w http.ResponseWriter, r *http.Request, source, actionType string, row sqlc.Incident) {
	if imActionSource(source) {
		s.writeIMCallbackResult(w, r, source, true, imActionSuccessMessage(actionType))
		return
	}
	writeJSON(w, http.StatusOK, incidentDetail(row))
}

func imActionSuccessMessage(actionType string) string {
	switch actionType {
	case "ack":
		return "已认领"
	case "snooze":
		return "已延时"
	case "resolve":
		return "已关闭"
	case "unack":
		return "已取消认领"
	default:
		return "操作成功"
	}
}

func (s *Server) applyIncidentAction(w http.ResponseWriter, r *http.Request, incidentID, actionType, source string, user sqlc.User, req incidentActionRequest) {
	id, err := parseUUID(incidentID)
	if err != nil {
		s.writeActionError(w, r, source, http.StatusBadRequest, "invalid_id", "无效的卡片操作")
		return
	}
	if req.Version <= 0 {
		s.writeActionError(w, r, source, http.StatusBadRequest, "invalid_version", "无效的卡片操作")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	row, err := q.GetIncident(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.writeActionError(w, r, source, http.StatusNotFound, "not_found", "故障不存在")
			return
		}
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}
	if int(row.Version) != req.Version {
		if alreadyInResultingState(actionType, row.Status) {
			s.writeActionSuccess(w, r, source, actionType, row)
			return
		}
		s.writeActionError(w, r, source, http.StatusConflict, "conflict", "操作冲突")
		return
	}

	assigneeID := req.AssigneeID
	if actionType == "reassign" {
		resolved, err := s.resolveReassignTarget(r, q, req)
		if err != nil {
			s.writeActionError(w, r, source, http.StatusBadRequest, "invalid_assignee", "操作失败")
			return
		}
		assigneeID = resolved
	}

	events, err := q.ListIncidentEvents(r.Context(), row.ID)
	if err != nil {
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}
	current := incident.Incident{
		Status:              row.Status,
		Version:             int(row.Version),
		AssigneeID:          formatUUID(row.AssigneeID),
		SnoozedTotalMinutes: snoozedTotalMinutes(events),
	}
	next, err := incident.Apply(current, incident.Action{
		Type:            actionType,
		ActorID:         formatUUID(user.ID),
		DurationMinutes: req.DurationMinutes,
		AssigneeID:      assigneeID,
	})
	if err != nil {
		s.writeActionError(w, r, source, http.StatusBadRequest, "invalid_transition", "操作失败")
		return
	}
	if next.Version == current.Version {
		s.writeActionSuccess(w, r, source, actionType, row)
		return
	}

	now := time.Now().UTC()
	params := lockedUpdateFrom(row, next, now)
	updated, err := q.UpdateIncidentLocked(r.Context(), params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.writeActionError(w, r, source, http.StatusConflict, "conflict", "操作冲突")
			return
		}
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}

	detail := map[string]any{"from": row.Status, "to": next.Status}
	if actionType == "snooze" {
		detail["duration_minutes"] = req.DurationMinutes
	}
	if actionType == "reassign" {
		detail["assignee_id"] = next.AssigneeID
	}
	if err := writeIncidentEventFrom(r, q, updated.ID, user.ID, source, actionType, detail); err != nil {
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}
	if cancelsIncidentJobs(actionType) {
		if err := q.DeleteUnlockedJobsByIncidentID(r.Context(), formatUUID(updated.ID)); err != nil {
			s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
			return
		}
	}
	if actionType == "snooze" {
		if err := enqueueSnoozeJob(r, q, updated.ID, now.Add(time.Duration(req.DurationMinutes)*time.Minute)); err != nil {
			s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}
	if actionType == "ack" {
		if err := s.escalate.OnAck(r.Context(), formatUUID(updated.ID)); err != nil {
			s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
			return
		}
	}
	if actionType == "unack" {
		if err := s.escalate.MaybeStart(r.Context(), formatUUID(updated.ID)); err != nil {
			s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
			return
		}
	}
	if s.sender != nil {
		_ = s.sender.SyncIncident(r.Context(), formatUUID(updated.ID))
	}
	s.writeActionSuccess(w, r, source, actionType, updated)
}

func (s *Server) handleCommentIncident(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req commentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Body == "" {
		writeError(w, http.StatusBadRequest, "invalid_comment")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	row, err := q.GetIncident(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	event, err := q.CreateIncidentEvent(r.Context(), sqlc.CreateIncidentEventParams{
		IncidentID: row.ID,
		ActorID:    user.ID,
		Source:     "ui",
		Action:     "comment",
		Detail:     mustJSON(map[string]any{"body": req.Body}),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, incidentEventResponse{
		ID:        formatUUID(event.ID),
		ActorID:   formatUUID(event.ActorID),
		Source:    event.Source,
		Action:    event.Action,
		Detail:    json.RawMessage(event.Detail),
		CreatedAt: formatTime(event.CreatedAt),
	})
}

type incidentFilters struct {
	ServiceID pgtype.UUID
	Severity  pgtype.Text
	Status    pgtype.Text
}

func parseIncidentFilters(w http.ResponseWriter, r *http.Request) (incidentFilters, bool) {
	var filters incidentFilters
	if raw := strings.TrimSpace(r.URL.Query().Get("service_id")); raw != "" {
		id, err := parseUUID(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return incidentFilters{}, false
		}
		filters.ServiceID = id
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("service")); raw != "" && !filters.ServiceID.Valid {
		id, err := parseUUID(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_service")
			return incidentFilters{}, false
		}
		filters.ServiceID = id
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("severity")); raw != "" {
		if raw != "P1" && raw != "P2" && raw != "P3" {
			writeError(w, http.StatusBadRequest, "invalid_severity")
			return incidentFilters{}, false
		}
		filters.Severity = pgtype.Text{String: raw, Valid: true}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("status")); raw != "" {
		switch raw {
		case "Triggered", "Acknowledged", "Snoozed", "Resolved", "Suppressed":
			filters.Status = pgtype.Text{String: raw, Valid: true}
		default:
			writeError(w, http.StatusBadRequest, "invalid_status")
			return incidentFilters{}, false
		}
	}
	return filters, true
}

func (s *Server) resolveReassignTarget(r *http.Request, q *sqlc.Queries, req incidentActionRequest) (string, error) {
	if req.ScheduleID != "" {
		scheduleID, err := parseUUID(req.ScheduleID)
		if err != nil {
			return "", err
		}
		row, err := q.GetSchedule(r.Context(), scheduleID)
		if err != nil {
			return "", err
		}
		overrides, err := q.ListScheduleOverrides(r.Context(), row.ID)
		if err != nil {
			return "", err
		}
		return schedule.OnCall(toRotateSchedule(row), toRotateOverrides(overrides), time.Now())
	}
	if req.AssigneeID == "" {
		return "", errors.New("assignee required")
	}
	userID, err := parseUUID(req.AssigneeID)
	if err != nil {
		return "", err
	}
	if _, err := q.GetUserByID(r.Context(), userID); err != nil {
		return "", err
	}
	return formatUUID(userID), nil
}

func lockedUpdateFrom(row sqlc.Incident, next incident.Incident, now time.Time) sqlc.UpdateIncidentLockedParams {
	params := sqlc.UpdateIncidentLockedParams{
		ID:             row.ID,
		Version:        row.Version,
		Status:         next.Status,
		AssigneeID:     row.AssigneeID,
		AcknowledgedAt: row.AcknowledgedAt,
		ResolvedAt:     row.ResolvedAt,
		SnoozedUntil:   row.SnoozedUntil,
		ResolveReason:  row.ResolveReason,
		UpdatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}
	switch next.Status {
	case "Acknowledged":
		params.AssigneeID = mustUUID(next.AssigneeID)
		if !params.AcknowledgedAt.Valid {
			params.AcknowledgedAt = pgtype.Timestamptz{Time: now, Valid: true}
		}
		params.SnoozedUntil = pgtype.Timestamptz{}
	case "Triggered":
		if next.AssigneeID == "" {
			params.AssigneeID = pgtype.UUID{}
			params.AcknowledgedAt = pgtype.Timestamptz{}
		} else {
			params.AssigneeID = mustUUID(next.AssigneeID)
		}
		params.SnoozedUntil = pgtype.Timestamptz{}
	case "Snoozed":
		if next.AssigneeID != "" {
			params.AssigneeID = mustUUID(next.AssigneeID)
		}
		if next.SnoozeMinutes > 0 {
			params.SnoozedUntil = pgtype.Timestamptz{Time: now.Add(time.Duration(next.SnoozeMinutes) * time.Minute), Valid: true}
		}
	case "Resolved":
		params.ResolvedAt = pgtype.Timestamptz{Time: now, Valid: true}
		params.ResolveReason = pgtype.Text{String: "manual", Valid: true}
		params.SnoozedUntil = pgtype.Timestamptz{}
	}
	if next.Status != "Triggered" && next.AssigneeID != "" {
		params.AssigneeID = mustUUID(next.AssigneeID)
	}
	return params
}

func writeIncidentEvent(r *http.Request, q *sqlc.Queries, incidentID, actorID pgtype.UUID, action string, detail map[string]any) error {
	return writeIncidentEventFrom(r, q, incidentID, actorID, "ui", action, detail)
}

func writeIncidentEventFrom(r *http.Request, q *sqlc.Queries, incidentID, actorID pgtype.UUID, source, action string, detail map[string]any) error {
	_, err := q.CreateIncidentEvent(r.Context(), sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		ActorID:    actorID,
		Source:     source,
		Action:     action,
		Detail:     mustJSON(detail),
	})
	return err
}

func enqueueSnoozeJob(r *http.Request, q *sqlc.Queries, incidentID pgtype.UUID, runAt time.Time) error {
	id := formatUUID(incidentID)
	payload, err := json.Marshal(map[string]string{"incident_id": id})
	if err != nil {
		return err
	}
	_, err = q.UpsertJob(r.Context(), sqlc.UpsertJobParams{
		Kind:      "snooze",
		Payload:   payload,
		RunAt:     pgtype.Timestamptz{Time: runAt, Valid: true},
		UniqueKey: pgtype.Text{String: "snooze:" + id, Valid: true},
	})
	return err
}

func alreadyInResultingState(actionType, status string) bool {
	switch actionType {
	case "ack":
		return status == "Acknowledged"
	case "resolve":
		return status == "Resolved"
	case "snooze":
		return status == "Snoozed"
	default:
		return false
	}
}

func cancelsIncidentJobs(actionType string) bool {
	return actionType == "ack" || actionType == "unack" || actionType == "snooze" || actionType == "resolve"
}

func snoozedTotalMinutes(events []sqlc.IncidentEvent) int {
	total := 0
	for _, event := range events {
		if event.Action != "snooze" {
			continue
		}
		var detail struct {
			DurationMinutes int `json:"duration_minutes"`
		}
		if err := json.Unmarshal(event.Detail, &detail); err != nil {
			continue
		}
		total += detail.DurationMinutes
	}
	return total
}

func incidentEventsDetail(rows []sqlc.IncidentEvent) []incidentEventResponse {
	out := make([]incidentEventResponse, 0, len(rows))
	for _, row := range rows {
		item := incidentEventResponse{
			ID:        formatUUID(row.ID),
			Source:    row.Source,
			Action:    row.Action,
			Detail:    json.RawMessage(row.Detail),
			CreatedAt: formatTime(row.CreatedAt),
		}
		if row.ActorID.Valid {
			item.ActorID = formatUUID(row.ActorID)
		}
		if len(item.Detail) == 0 {
			item.Detail = json.RawMessage(`{}`)
		}
		out = append(out, item)
	}
	return out
}

func incidentAlertsDetail(rows []sqlc.Alert) []incidentAlertResponse {
	out := make([]incidentAlertResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, incidentAlertResponse{
			ID:          formatUUID(row.ID),
			Fingerprint: row.Fingerprint,
			Title:       row.Title,
			Severity:    row.Severity,
			Status:      row.Status,
		})
	}
	return out
}

func manualFingerprint() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "manual-" + hex.EncodeToString(buf[:]), nil
}

func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return []byte(`{}`)
	}
	return raw
}

func mustUUID(raw string) pgtype.UUID {
	id, err := parseUUID(raw)
	if err != nil {
		return pgtype.UUID{}
	}
	return id
}

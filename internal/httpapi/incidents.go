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

// incidentResponse 是故障列表/详情的 JSON 形态。Version 给前端做乐观锁；Unclaimed / NoNotifyTarget 来自时间线事件。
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

// incidentEventResponse 是故障时间线上的一条事件，例如 ack、notified、comment。
type incidentEventResponse struct {
	ID        string          `json:"id"`
	ActorID   string          `json:"actor_id,omitempty"`
	Source    string          `json:"source"`
	Action    string          `json:"action"`
	Detail    json.RawMessage `json:"detail"`
	CreatedAt string          `json:"created_at"`
}

// incidentAlertResponse 是挂在故障下的一条原始告警摘要。
type incidentAlertResponse struct {
	ID              string `json:"id"`
	Fingerprint     string `json:"fingerprint"`
	Title           string `json:"title"`
	Severity        string `json:"severity"`
	Status          string `json:"status"`
	IntegrationID   string `json:"integration_id,omitempty"`
	IntegrationName string `json:"integration_name,omitempty"`
}

// incidentDetailResponse 在故障字段之外附带时间线和关联告警。
type incidentDetailResponse struct {
	incidentResponse
	Events          []incidentEventResponse `json:"events"`
	Alerts          []incidentAlertResponse `json:"alerts"`
	Recommendations []kbResponse            `json:"recommendations"`
}

// createIncidentRequest 是人工建单请求。IdempotencyKey 用于 HTTP 幂等，重复提交返回已有故障。
type createIncidentRequest struct {
	ServiceID      string `json:"service_id"`
	Title          string `json:"title"`
	Severity       string `json:"severity"`
	IdempotencyKey string `json:"idempotency_key"`
}

// incidentActionRequest 是认领/延时/改派/关闭的请求体。Version 必须等于当前故障版本，否则 409。
type incidentActionRequest struct {
	Version         int    `json:"version"`
	DurationMinutes int    `json:"duration_minutes"`
	AssigneeID      string `json:"assignee_id"`
	ScheduleID      string `json:"schedule_id"`
}

// commentRequest 是故障评论请求。
type commentRequest struct {
	Body string `json:"body"`
}

// incidentDetail 把数据库故障行转成 API 响应，空的可空字段不会出现在 JSON 里。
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

// handleListIncidents 分页列出故障，可按服务、严重级别、状态过滤。
func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	filters, ok := s.parseIncidentFilters(w, r)
	if !ok {
		return
	}
	total, err := s.queries.CountIncidents(r.Context(), sqlc.CountIncidentsParams{
		ServiceID:   filters.ServiceID,
		Severity:    filters.Severity,
		Status:      filters.Status,
		AssigneeID:  filters.AssigneeID,
		AssigneeIds: filters.AssigneeIDs,
		Q:           filters.Q,
		CreatedFrom: filters.CreatedFrom,
		CreatedTo:   filters.CreatedTo,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListIncidents(r.Context(), sqlc.ListIncidentsParams{
		ServiceID:   filters.ServiceID,
		Severity:    filters.Severity,
		Status:      filters.Status,
		AssigneeID:  filters.AssigneeID,
		AssigneeIds: filters.AssigneeIDs,
		Q:           filters.Q,
		CreatedFrom: filters.CreatedFrom,
		CreatedTo:   filters.CreatedTo,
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

// handleGetIncident 返回故障详情，包括时间线和关联告警。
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
		Alerts:           s.incidentAlertsDetail(r, alerts),
		Recommendations:  s.recommendKB(r, row, alerts),
	})
}

// attachIncidentFlags 给列表项补上 Unclaimed / NoNotifyTarget。读事件失败时保持默认 false，不让列表接口整体失败。
func (s *Server) attachIncidentFlags(r *http.Request, row sqlc.Incident, resp *incidentResponse) {
	events, err := s.queries.ListIncidentEvents(r.Context(), row.ID)
	if err != nil {
		return
	}
	s.attachIncidentFlagsFromEvents(row, events, resp)
}

// attachIncidentFlagsFromEvents 仅对 Triggered 故障扫描时间线：升级耗尽标未认领，找不到通知对象标 NoNotifyTarget。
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

// handleCreateIncident 支持人工建单。
// Idempotency-Key（或 body 里的 idempotency_key）会写成固定指纹；重复提交返回已有故障，这是 HTTP 幂等键模式。
func (s *Server) handleCreateIncident(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	var req createIncidentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	// 校验标题、服务、严重级别。缺省严重级别按 P3。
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

	// 幂等键优先读 body，其次读 Idempotency-Key 头。命中已有指纹则直接返回旧故障。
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

	// 写库放进事务：建故障和时间线事件要么一起成功，要么一起回滚。
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	// 事务内再查一次幂等键，挡住两个并发请求同时通过前面的预检查。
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
	// 提交后再启动升级。失败也不回滚建单，worker 的 MaybeStartOpen 会兜底补启动。
	_ = s.escalate.MaybeStart(r.Context(), formatUUID(row.ID))
	writeJSON(w, http.StatusCreated, incidentDetail(row))
}

// handleAckIncident 认领故障：Triggered → Acknowledged。
func (s *Server) handleAckIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "ack")
}

// handleUnackIncident 取消认领：Acknowledged → Triggered，并重新启动升级。
func (s *Server) handleUnackIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "unack")
}

// handleSnoozeIncident 延时故障：Acknowledged → Snoozed，到期后由 worker 拉回 Triggered。
func (s *Server) handleSnoozeIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "snooze")
}

// handleReassignIncident 改派处理人，可指定用户或按排班取当前值班人。
func (s *Server) handleReassignIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "reassign")
}

// handleResolveIncident 人工关闭故障。
func (s *Server) handleResolveIncident(w http.ResponseWriter, r *http.Request) {
	s.handleIncidentAction(w, r, "resolve")
}

// handleIncidentAction 解析路径 ID 和 JSON 后，交给 applyIncidentAction。UI 操作的 source 固定为 ui。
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

// imActionSource 判断这次操作是否来自企业微信/飞书卡片，以便改用 IM 平台要求的响应格式。
func imActionSource(source string) bool {
	return source == "wecom" || source == "feishu"
}

// writeActionError 按来源写失败响应：IM 回 toast/文本，UI 回 JSON error code。
func (s *Server) writeActionError(w http.ResponseWriter, r *http.Request, source string, status int, code, imMessage string) {
	if imActionSource(source) {
		s.writeIMCallbackResult(w, r, source, false, imMessage)
		return
	}
	writeError(w, status, code)
}

// writeActionSuccess 按来源写成功响应：IM 回中文提示，UI 回最新故障 JSON。
func (s *Server) writeActionSuccess(w http.ResponseWriter, r *http.Request, source, actionType string, row sqlc.Incident) {
	if imActionSource(source) {
		s.writeIMCallbackResult(w, r, source, true, imActionSuccessMessage(actionType))
		return
	}
	writeJSON(w, http.StatusOK, incidentDetail(row))
}

// imActionSuccessMessage 把操作类型转成卡片回调成功时的中文提示。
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

// applyIncidentAction 是 UI 和 IM 卡片共用的故障操作入口。
// 客户端必须带上当前 version；对不上且尚未到达目标状态则 409。
// 真正写库用 UpdateIncidentLocked（WHERE version = ?），这是乐观锁：并发操作只有一个能成功。
func (s *Server) applyIncidentAction(w http.ResponseWriter, r *http.Request, incidentID, actionType, source string, user sqlc.User, req incidentActionRequest) {
	// 校验故障 ID 和乐观锁 version。version 缺失直接拒绝，避免无版本写入。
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
	// version 不匹配时，若故障已经处于该操作的目标状态，按成功返回，兼容卡片重复点击。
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
		// 改派目标可以是用户 ID，也可以是排班 ID（取该时刻值班人）。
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
	// 状态机：根据当前状态和动作算出下一状态。非法流转返回 invalid_transition。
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
	// 幂等：已经处于目标状态时 Apply 不增加 version，直接当成功返回。
	if next.Version == current.Version {
		s.writeActionSuccess(w, r, source, actionType, row)
		return
	}

	now := time.Now().UTC()
	params := lockedUpdateFrom(row, next, now)
	// 乐观锁写库：WHERE version = 旧值。并发时只有一个请求能更新成功。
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
	// 认领/取消认领/延时/关闭后，删掉尚未执行的升级和通知任务，避免状态已变仍继续呼叫。
	if cancelsIncidentJobs(actionType) {
		if err := q.DeleteUnlockedJobsByIncidentID(r.Context(), formatUUID(updated.ID)); err != nil {
			s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
			return
		}
	}
	if actionType == "snooze" {
		// 入队 snooze 任务，到期后 worker 把故障拉回 Triggered。
		if err := enqueueSnoozeJob(r, q, updated.ID, now.Add(time.Duration(req.DurationMinutes)*time.Minute)); err != nil {
			s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		s.writeActionError(w, r, source, http.StatusInternalServerError, "internal_error", "操作失败")
		return
	}
	// 提交后再安排后续任务：认领则排 ack 超时；取消认领则重新启动升级。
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
	// 同步 IM 卡片是尽力而为，失败不回滚已经成功的状态变更。
	if s.sender != nil {
		_ = s.sender.SyncIncident(r.Context(), formatUUID(updated.ID))
	}
	s.writeActionSuccess(w, r, source, actionType, updated)
}

// handleCommentIncident 给故障追加一条评论事件，不改变故障状态。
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

// incidentFilters 是列表查询的可选过滤条件。Valid 为 false 表示该条件未传。
type incidentFilters struct {
	ServiceID   pgtype.UUID
	Severity    pgtype.Text
	Status      pgtype.Text
	AssigneeID  pgtype.UUID
	AssigneeIDs []pgtype.UUID
	Q           pgtype.Text
	CreatedFrom pgtype.Timestamptz
	CreatedTo   pgtype.Timestamptz
}

// parseIncidentFilters 解析 service_id / service、severity、status。非法值直接写 400 并返回 false。
func (s *Server) parseIncidentFilters(w http.ResponseWriter, r *http.Request) (incidentFilters, bool) {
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
	if raw := strings.TrimSpace(r.URL.Query().Get("q")); raw != "" {
		filters.Q = pgtype.Text{String: raw, Valid: true}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("created_from")); raw != "" {
		parsed, err := parseTime(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_time")
			return incidentFilters{}, false
		}
		filters.CreatedFrom = parsed
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("created_to")); raw != "" {
		parsed, err := parseTime(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_time")
			return incidentFilters{}, false
		}
		filters.CreatedTo = parsed
	}
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	user, _ := currentUser(r)
	switch scope {
	case "", "all":
	case "mine":
		filters.AssigneeID = user.ID
	case "my_teams":
		ids, err := s.teamAssigneeIDs(r, user.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return incidentFilters{}, false
		}
		filters.AssigneeIDs = ids
	default:
		writeError(w, http.StatusBadRequest, "invalid_scope")
		return incidentFilters{}, false
	}
	return filters, true
}

func (s *Server) teamAssigneeIDs(r *http.Request, userID pgtype.UUID) ([]pgtype.UUID, error) {
	teamIDs, err := s.queries.ListTeamIDsByUser(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	if len(teamIDs) == 0 {
		return []pgtype.UUID{}, nil
	}
	return s.queries.ListUserIDsByTeamIDs(r.Context(), teamIDs)
}

// resolveReassignTarget 解析改派目标：有 schedule_id 则取当前值班人，否则校验 assignee_id 对应用户存在。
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
		layers, err := q.ListScheduleLayers(r.Context(), row.ID)
		if err != nil {
			return "", err
		}
		return schedule.OnCallLayered(toRotateSchedule(row), int(row.WeekdayMask), toRotateLayers(layers), toRotateOverrides(overrides), time.Now())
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

// lockedUpdateFrom 根据状态机结果组装乐观锁更新参数：认领写处理人和时间，关闭写 resolved_at，延时写 snoozed_until。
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

// writeIncidentEvent 以 ui 为来源写一条故障时间线事件。
func writeIncidentEvent(r *http.Request, q *sqlc.Queries, incidentID, actorID pgtype.UUID, action string, detail map[string]any) error {
	return writeIncidentEventFrom(r, q, incidentID, actorID, "ui", action, detail)
}

// writeIncidentEventFrom 写入时间线，source 区分 ui / wecom / feishu，方便事后审计操作来自哪里。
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

// enqueueSnoozeJob 用 unique key snooze:<incident> 入队延时到期任务。重复延时会覆盖同一条任务的 run_at。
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

// alreadyInResultingState 判断故障是否已经处于该操作的目标状态，用于兼容卡片重复点击。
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

// cancelsIncidentJobs 表示该操作会取消尚未执行的升级/通知任务。
func cancelsIncidentJobs(actionType string) bool {
	return actionType == "ack" || actionType == "unack" || actionType == "snooze" || actionType == "resolve"
}

// snoozedTotalMinutes 累加时间线上所有 snooze 事件的时长，供状态机检查 24 小时上限。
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

// incidentEventsDetail 把时间线行转成 API 响应。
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

// incidentAlertsDetail 把关联告警转成 API 响应。
func (s *Server) incidentAlertsDetail(r *http.Request, rows []sqlc.Alert) []incidentAlertResponse {
	out := make([]incidentAlertResponse, 0, len(rows))
	names := map[string]string{}
	for _, row := range rows {
		item := incidentAlertResponse{
			ID:          formatUUID(row.ID),
			Fingerprint: row.Fingerprint,
			Title:       row.Title,
			Severity:    row.Severity,
			Status:      row.Status,
		}
		if row.IntegrationID.Valid {
			id := formatUUID(row.IntegrationID)
			item.IntegrationID = id
			if name, ok := names[id]; ok {
				item.IntegrationName = name
			} else if integration, err := s.queries.GetIntegration(r.Context(), row.IntegrationID); err == nil {
				names[id] = integration.Name
				item.IntegrationName = integration.Name
			}
		}
		out = append(out, item)
	}
	return out
}

// manualFingerprint 为没有幂等键的人工建单生成随机指纹，避免和监控告警指纹冲突。
func manualFingerprint() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "manual-" + hex.EncodeToString(buf[:]), nil
}

// mustJSON 序列化失败时回退成空对象，避免时间线 detail 写成非法 JSON。
func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return []byte(`{}`)
	}
	return raw
}

// mustUUID 解析失败时返回无效 UUID，调用方应保证传入的是合法 ID。
func mustUUID(raw string) pgtype.UUID {
	id, err := parseUUID(raw)
	if err != nil {
		return pgtype.UUID{}
	}
	return id
}

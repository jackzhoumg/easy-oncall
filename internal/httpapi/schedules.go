package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// scheduleRequest 是创建/更新排班的请求。Rotation 只能是 daily / weekly / hours。
type scheduleRequest struct {
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
	WeekdayMask   *int32   `json:"weekday_mask"`
	HandoffNotify *bool    `json:"handoff_notify"`
}

// scheduleResponse 是排班的 JSON 形态。Participants 按轮换顺序排列。
type scheduleResponse struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours,omitempty"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
	WeekdayMask   int32    `json:"weekday_mask"`
	HandoffNotify bool     `json:"handoff_notify"`
}

// overrideRequest 是临时换班请求，窗口为 [starts_at, ends_at)。
type overrideRequest struct {
	UserID   string `json:"user_id"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

// overrideResponse 是一条换班记录。
type overrideResponse struct {
	ID         string `json:"id"`
	ScheduleID string `json:"schedule_id"`
	UserID     string `json:"user_id"`
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
}

// onCallResponse 返回某一时刻的主值班人，以及下一班交接信息。
type onCallResponse struct {
	UserID     string `json:"user_id"`
	NextUserID string `json:"next_user_id,omitempty"`
	HandoffAt  string `json:"handoff_at,omitempty"`
	Override   bool   `json:"override"`
}

// formatTime 把数据库时间格式化成 RFC3339 UTC 字符串；无效时间返回空串。
func formatTime(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

// parseTime 解析 RFC3339 时间字符串。
func parseTime(raw string) (pgtype.Timestamptz, error) {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return pgtype.Timestamptz{}, err
	}
	return pgtype.Timestamptz{Time: t, Valid: true}, nil
}

// uuidStrings 把 UUID 切片转成字符串切片，供 JSON 输出。
func uuidStrings(ids []pgtype.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, formatUUID(id))
	}
	return out
}

// scheduleDetail 把排班行转成 API 响应。
func scheduleDetail(row sqlc.Schedule) scheduleResponse {
	resp := scheduleResponse{
		ID:           formatUUID(row.ID),
		Name:         row.Name,
		Rotation:     row.Rotation,
		Participants: uuidStrings(row.Participants),
		StartsAt:     formatTime(row.StartsAt),
	}
	if row.IntervalHours.Valid {
		v := row.IntervalHours.Int32
		resp.IntervalHours = &v
	}
	resp.WeekdayMask = row.WeekdayMask
	if resp.WeekdayMask == 0 {
		resp.WeekdayMask = 127
	}
	resp.HandoffNotify = row.HandoffNotify
	return resp
}

// overrideDetail 把换班行转成 API 响应。
func overrideDetail(row sqlc.ScheduleOverride) overrideResponse {
	return overrideResponse{
		ID:         formatUUID(row.ID),
		ScheduleID: formatUUID(row.ScheduleID),
		UserID:     formatUUID(row.UserID),
		StartsAt:   formatTime(row.StartsAt),
		EndsAt:     formatTime(row.EndsAt),
	}
}

// validRotation 校验轮换方式。hours 还要求 interval_hours > 0。
func validRotation(rotation string) bool {
	return rotation == "daily" || rotation == "weekly" || rotation == "hours"
}

// parseParticipants 解析参与人 ID，并确认每个用户都存在。空列表视为非法。
func (s *Server) parseParticipants(r *http.Request, raw []string) ([]pgtype.UUID, error) {
	if len(raw) == 0 {
		return nil, errors.New("participants required")
	}
	out := make([]pgtype.UUID, 0, len(raw))
	for _, item := range raw {
		id, err := parseUUID(item)
		if err != nil {
			return nil, err
		}
		if _, err := s.queries.GetUserByID(r.Context(), id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// intervalHoursValue 处理 interval_hours：hours 轮换必须为正；daily/weekly 可省略。
func intervalHoursValue(rotation string, raw *int32) (pgtype.Int4, error) {
	if rotation != "hours" {
		if raw == nil {
			return pgtype.Int4{}, nil
		}
		return pgtype.Int4{Int32: *raw, Valid: true}, nil
	}
	if raw == nil || *raw <= 0 {
		return pgtype.Int4{}, errors.New("interval_hours required")
	}
	return pgtype.Int4{Int32: *raw, Valid: true}, nil
}

// toRotateSchedule 把数据库排班转成 rotate 包计算值班人的结构。
func toRotateSchedule(row sqlc.Schedule) schedule.Schedule {
	hours := 0
	if row.IntervalHours.Valid {
		hours = int(row.IntervalHours.Int32)
	}
	return schedule.Schedule{
		Rotation:      row.Rotation,
		IntervalHours: hours,
		Participants:  uuidStrings(row.Participants),
		StartsAt:      row.StartsAt.Time,
	}
}

// toRotateOverrides 把换班记录转成 rotate 包使用的 Override 列表。
func toRotateOverrides(rows []sqlc.ScheduleOverride) []schedule.Override {
	out := make([]schedule.Override, 0, len(rows))
	for _, row := range rows {
		out = append(out, schedule.Override{
			UserID:   formatUUID(row.UserID),
			StartsAt: row.StartsAt.Time,
			EndsAt:   row.EndsAt.Time,
		})
	}
	return out
}

// overrideEnded 判断换班窗口是否已经结束。已结束的换班不允许再改或删，避免改写历史值班。
func overrideEnded(row sqlc.ScheduleOverride, now time.Time) bool {
	return row.EndsAt.Valid && !row.EndsAt.Time.After(now)
}

// pathOverrideID 从路径取出 override_id。
func pathOverrideID(r *http.Request) (pgtype.UUID, error) {
	return parseUUID(r.PathValue("override_id"))
}

// handleListSchedules 分页列出排班。
func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountSchedules(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListSchedules(r.Context(), sqlc.ListSchedulesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]scheduleResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, scheduleDetail(row))
	}
	writeList(w, out, page, total)
}

// handleCreateSchedule 创建排班。名称冲突返回 409。
func (s *Server) handleCreateSchedule(w http.ResponseWriter, r *http.Request) {
	var req scheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	// 校验名称、轮换方式、开始时间和参与人。
	if req.Name == "" || !validRotation(req.Rotation) || req.StartsAt == "" {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	participants, err := s.parseParticipants(r, req.Participants)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	interval, err := intervalHoursValue(req.Rotation, req.IntervalHours)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	startsAt, err := parseTime(req.StartsAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	mask := int32(127)
	if req.WeekdayMask != nil && *req.WeekdayMask > 0 {
		mask = *req.WeekdayMask
	}
	handoff := false
	if req.HandoffNotify != nil {
		handoff = *req.HandoffNotify
	}
	row, err := s.queries.CreateSchedule(r.Context(), sqlc.CreateScheduleParams{
		Name:          req.Name,
		Rotation:      req.Rotation,
		IntervalHours: interval,
		Participants:  participants,
		StartsAt:      startsAt,
		WeekdayMask:   mask,
		HandoffNotify: handoff,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, scheduleDetail(row))
}

// loadSchedule 按路径 ID 加载排班。失败时已经写好 HTTP 错误，调用方只需看 ok。
func (s *Server) loadSchedule(w http.ResponseWriter, r *http.Request) (sqlc.Schedule, bool) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return sqlc.Schedule{}, false
	}
	row, err := s.queries.GetSchedule(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return sqlc.Schedule{}, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return sqlc.Schedule{}, false
	}
	return row, true
}

// handleGetSchedule 返回单个排班。
func (s *Server) handleGetSchedule(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, scheduleDetail(row))
}

// handleUpdateSchedule 部分更新排班。未传的字段沿用旧值。
func (s *Server) handleUpdateSchedule(w http.ResponseWriter, r *http.Request) {
	existing, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	var req scheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	name := req.Name
	if name == "" {
		name = existing.Name
	}
	rotation := req.Rotation
	if rotation == "" {
		rotation = existing.Rotation
	}
	if !validRotation(rotation) {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	participants := existing.Participants
	if req.Participants != nil {
		parsed, err := s.parseParticipants(r, req.Participants)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_schedule")
			return
		}
		participants = parsed
	}
	interval := existing.IntervalHours
	if req.IntervalHours != nil || rotation == "hours" {
		parsed, err := intervalHoursValue(rotation, req.IntervalHours)
		if err != nil {
			if rotation == "hours" && req.IntervalHours == nil && existing.IntervalHours.Valid && existing.IntervalHours.Int32 > 0 {
				parsed = existing.IntervalHours
			} else {
				writeError(w, http.StatusBadRequest, "invalid_schedule")
				return
			}
		}
		interval = parsed
	}
	if rotation != "hours" && req.IntervalHours == nil {
		interval = pgtype.Int4{}
	}
	startsAt := existing.StartsAt
	if req.StartsAt != "" {
		parsed, err := parseTime(req.StartsAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_schedule")
			return
		}
		startsAt = parsed
	}
	mask := existing.WeekdayMask
	if req.WeekdayMask != nil && *req.WeekdayMask > 0 {
		mask = *req.WeekdayMask
	}
	handoff := existing.HandoffNotify
	if req.HandoffNotify != nil {
		handoff = *req.HandoffNotify
	}
	row, err := s.queries.UpdateSchedule(r.Context(), sqlc.UpdateScheduleParams{
		ID:            existing.ID,
		Name:          name,
		Rotation:      rotation,
		IntervalHours: interval,
		Participants:  participants,
		StartsAt:      startsAt,
		WeekdayMask:   mask,
		HandoffNotify: handoff,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, scheduleDetail(row))
}

// handleDeleteSchedule 删除排班。若仍被升级步骤引用则 409，避免升级时找不到值班人。
func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	refs, err := s.queries.CountEscalationStepsByTarget(r.Context(), sqlc.CountEscalationStepsByTargetParams{
		TargetType: "schedule",
		TargetID:   row.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if refs > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if err := s.queries.DeleteSchedule(r.Context(), row.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleGetOnCall 查询某排班在指定时刻的值班人。可用 query at=RFC3339 回看历史或预览未来班次。
func (s *Server) handleGetOnCall(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	at := time.Now()
	if raw := r.URL.Query().Get("at"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_time")
			return
		}
		at = parsed
	}
	overrides, err := s.queries.ListScheduleOverrides(r.Context(), row.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rotateOverrides := toRotateOverrides(overrides)
	userID, nextUser, handoffAt, err := s.layeredOnCall(r, row, overrides, at)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	resp := onCallResponse{
		UserID:   userID,
		Override: schedule.CoveringOverride(rotateOverrides, at) != nil,
	}
	if nextUser != "" {
		resp.NextUserID = nextUser
		resp.HandoffAt = handoffAt.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleListOverrides 列出某排班下的全部换班记录。
func (s *Server) handleListOverrides(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	items, err := s.queries.ListScheduleOverrides(r.Context(), row.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]overrideResponse, 0, len(items))
	for _, item := range items {
		out = append(out, overrideDetail(item))
	}
	writeJSON(w, http.StatusOK, out)
}

// parseOverrideRequest 校验换班用户存在，且 ends_at 晚于 starts_at。
func (s *Server) parseOverrideRequest(r *http.Request, req overrideRequest) (pgtype.UUID, pgtype.Timestamptz, pgtype.Timestamptz, error) {
	userID, err := parseUUID(req.UserID)
	if err != nil {
		return pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, err
	}
	if _, err := s.queries.GetUserByID(r.Context(), userID); err != nil {
		return pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, err
	}
	startsAt, err := parseTime(req.StartsAt)
	if err != nil {
		return pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, err
	}
	endsAt, err := parseTime(req.EndsAt)
	if err != nil {
		return pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, err
	}
	if !endsAt.Time.After(startsAt.Time) {
		return pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, errors.New("invalid window")
	}
	return userID, startsAt, endsAt, nil
}

// handleCreateOverride 为排班新增一条临时换班。
func (s *Server) handleCreateOverride(w http.ResponseWriter, r *http.Request) {
	sched, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	var req overrideRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	userID, startsAt, endsAt, err := s.parseOverrideRequest(r, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_override")
		return
	}
	row, err := s.queries.CreateScheduleOverride(r.Context(), sqlc.CreateScheduleOverrideParams{
		ScheduleID: sched.ID,
		UserID:     userID,
		StartsAt:   startsAt,
		EndsAt:     endsAt,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, overrideDetail(row))
}

// loadOverride 按排班 ID 和换班 ID 加载记录，防止跨排班访问别人的 override。
func (s *Server) loadOverride(w http.ResponseWriter, r *http.Request, scheduleID pgtype.UUID) (sqlc.ScheduleOverride, bool) {
	id, err := pathOverrideID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return sqlc.ScheduleOverride{}, false
	}
	row, err := s.queries.GetScheduleOverride(r.Context(), sqlc.GetScheduleOverrideParams{ID: id, ScheduleID: scheduleID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return sqlc.ScheduleOverride{}, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return sqlc.ScheduleOverride{}, false
	}
	return row, true
}

// handleGetOverride 返回单条换班记录。
func (s *Server) handleGetOverride(w http.ResponseWriter, r *http.Request) {
	sched, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	row, ok := s.loadOverride(w, r, sched.ID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, overrideDetail(row))
}

// handleUpdateOverride 更新尚未结束的换班。已结束的返回 409。
func (s *Server) handleUpdateOverride(w http.ResponseWriter, r *http.Request) {
	sched, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	existing, ok := s.loadOverride(w, r, sched.ID)
	if !ok {
		return
	}
	if overrideEnded(existing, time.Now()) {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	var req overrideRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	userID, startsAt, endsAt, err := s.parseOverrideRequest(r, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_override")
		return
	}
	row, err := s.queries.UpdateScheduleOverride(r.Context(), sqlc.UpdateScheduleOverrideParams{
		ID:         existing.ID,
		ScheduleID: sched.ID,
		UserID:     userID,
		StartsAt:   startsAt,
		EndsAt:     endsAt,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, overrideDetail(row))
}

// handleDeleteOverride 删除尚未结束的换班。已结束的返回 409。
func (s *Server) handleDeleteOverride(w http.ResponseWriter, r *http.Request) {
	sched, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	existing, ok := s.loadOverride(w, r, sched.ID)
	if !ok {
		return
	}
	if overrideEnded(existing, time.Now()) {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if err := s.queries.DeleteScheduleOverride(r.Context(), sqlc.DeleteScheduleOverrideParams{
		ID:         existing.ID,
		ScheduleID: sched.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

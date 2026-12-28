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

type scheduleRequest struct {
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
}

type scheduleResponse struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours,omitempty"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
}

type overrideRequest struct {
	UserID   string `json:"user_id"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

type overrideResponse struct {
	ID         string `json:"id"`
	ScheduleID string `json:"schedule_id"`
	UserID     string `json:"user_id"`
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
}

type onCallResponse struct {
	UserID string `json:"user_id"`
}

func formatTime(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

func parseTime(raw string) (pgtype.Timestamptz, error) {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return pgtype.Timestamptz{}, err
	}
	return pgtype.Timestamptz{Time: t, Valid: true}, nil
}

func uuidStrings(ids []pgtype.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, formatUUID(id))
	}
	return out
}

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
	return resp
}

func overrideDetail(row sqlc.ScheduleOverride) overrideResponse {
	return overrideResponse{
		ID:         formatUUID(row.ID),
		ScheduleID: formatUUID(row.ScheduleID),
		UserID:     formatUUID(row.UserID),
		StartsAt:   formatTime(row.StartsAt),
		EndsAt:     formatTime(row.EndsAt),
	}
}

func validRotation(rotation string) bool {
	return rotation == "daily" || rotation == "weekly" || rotation == "hours"
}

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

func overrideEnded(row sqlc.ScheduleOverride, now time.Time) bool {
	return row.EndsAt.Valid && !row.EndsAt.Time.After(now)
}

func pathOverrideID(r *http.Request) (pgtype.UUID, error) {
	return parseUUID(r.PathValue("override_id"))
}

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

func (s *Server) handleCreateSchedule(w http.ResponseWriter, r *http.Request) {
	var req scheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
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
	row, err := s.queries.CreateSchedule(r.Context(), sqlc.CreateScheduleParams{
		Name:          req.Name,
		Rotation:      req.Rotation,
		IntervalHours: interval,
		Participants:  participants,
		StartsAt:      startsAt,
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

func (s *Server) handleGetSchedule(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, scheduleDetail(row))
}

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
	row, err := s.queries.UpdateSchedule(r.Context(), sqlc.UpdateScheduleParams{
		ID:            existing.ID,
		Name:          name,
		Rotation:      rotation,
		IntervalHours: interval,
		Participants:  participants,
		StartsAt:      startsAt,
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
	userID, err := schedule.OnCall(toRotateSchedule(row), toRotateOverrides(overrides), at)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_schedule")
		return
	}
	writeJSON(w, http.StatusOK, onCallResponse{UserID: userID})
}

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

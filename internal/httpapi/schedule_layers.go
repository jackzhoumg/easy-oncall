package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type scheduleLayerRequest struct {
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
	StartHour     int32    `json:"start_hour"`
	EndHour       int32    `json:"end_hour"`
	WeekdayMask   int32    `json:"weekday_mask"`
}

type scheduleLayerResponse struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours,omitempty"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
	StartHour     int32    `json:"start_hour"`
	EndHour       int32    `json:"end_hour"`
	WeekdayMask   int32    `json:"weekday_mask"`
}

func layerDetail(row sqlc.ScheduleLayer) scheduleLayerResponse {
	resp := scheduleLayerResponse{
		ID:           formatUUID(row.ID),
		Name:         row.Name,
		Rotation:     row.Rotation,
		Participants: uuidStrings(row.Participants),
		StartsAt:     formatTime(row.StartsAt),
		StartHour:    row.StartHour,
		EndHour:      row.EndHour,
		WeekdayMask:  row.WeekdayMask,
	}
	if row.IntervalHours.Valid {
		v := row.IntervalHours.Int32
		resp.IntervalHours = &v
	}
	return resp
}

func toRotateLayers(rows []sqlc.ScheduleLayer) []schedule.Layer {
	out := make([]schedule.Layer, 0, len(rows))
	for _, row := range rows {
		item := schedule.Schedule{
			Rotation:     row.Rotation,
			Participants: uuidStrings(row.Participants),
			StartsAt:     row.StartsAt.Time,
		}
		if row.IntervalHours.Valid {
			item.IntervalHours = int(row.IntervalHours.Int32)
		}
		out = append(out, schedule.Layer{
			Name:        row.Name,
			Schedule:    item,
			StartHour:   int(row.StartHour),
			EndHour:     int(row.EndHour),
			WeekdayMask: int(row.WeekdayMask),
		})
	}
	return out
}

func (s *Server) handleListScheduleLayers(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	layers, err := s.queries.ListScheduleLayers(r.Context(), row.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]scheduleLayerResponse, 0, len(layers))
	for _, layer := range layers {
		out = append(out, layerDetail(layer))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handlePutScheduleLayers(w http.ResponseWriter, r *http.Request) {
	row, ok := s.loadSchedule(w, r)
	if !ok {
		return
	}
	var req struct {
		Items []scheduleLayerRequest `json:"items"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	params := make([]sqlc.CreateScheduleLayerParams, 0, len(req.Items))
	for _, item := range req.Items {
		if strings.TrimSpace(item.Name) == "" || !validRotation(item.Rotation) || item.StartsAt == "" {
			writeError(w, http.StatusBadRequest, "invalid_layer")
			return
		}
		if item.StartHour < 0 || item.StartHour > 23 || item.EndHour < 0 || item.EndHour > 24 {
			writeError(w, http.StatusBadRequest, "invalid_layer")
			return
		}
		participants, err := s.parseParticipants(r, item.Participants)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_layer")
			return
		}
		interval, err := intervalHoursValue(item.Rotation, item.IntervalHours)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_layer")
			return
		}
		startsAt, err := parseTime(item.StartsAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_layer")
			return
		}
		mask := item.WeekdayMask
		if mask <= 0 {
			mask = 127
		}
		params = append(params, sqlc.CreateScheduleLayerParams{
			ScheduleID:    row.ID,
			Name:          strings.TrimSpace(item.Name),
			Rotation:      item.Rotation,
			IntervalHours: interval,
			Participants:  participants,
			StartsAt:      startsAt,
			StartHour:     item.StartHour,
			EndHour:       item.EndHour,
			WeekdayMask:   mask,
		})
	}
	out := make([]scheduleLayerResponse, 0, len(params))
	if err := s.withTx(r.Context(), func(q *sqlc.Queries) error {
		if err := q.DeleteScheduleLayers(r.Context(), row.ID); err != nil {
			return err
		}
		for _, item := range params {
			created, err := q.CreateScheduleLayer(r.Context(), item)
			if err != nil {
				return err
			}
			out = append(out, layerDetail(created))
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) layeredOnCall(r *http.Request, row sqlc.Schedule, overrides []sqlc.ScheduleOverride, at time.Time) (string, string, time.Time, error) {
	layers, err := s.queries.ListScheduleLayers(r.Context(), row.ID)
	if err != nil {
		return "", "", time.Time{}, err
	}
	userID, err := schedule.OnCallLayered(toRotateSchedule(row), int(row.WeekdayMask), toRotateLayers(layers), toRotateOverrides(overrides), at)
	if err != nil {
		return "", "", time.Time{}, err
	}
	nextUser, handoffAt, nextErr := schedule.NextHandoffLayered(toRotateSchedule(row), int(row.WeekdayMask), toRotateLayers(layers), toRotateOverrides(overrides), at)
	if nextErr != nil {
		return userID, "", time.Time{}, nil
	}
	return userID, nextUser, handoffAt, nil
}

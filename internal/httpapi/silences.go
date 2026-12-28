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

type silenceRequest struct {
	ServiceID *string           `json:"service_id"`
	Matchers  map[string]string `json:"matchers"`
	StartsAt  string            `json:"starts_at"`
	EndsAt    string            `json:"ends_at"`
	Comment   string            `json:"comment"`
}

type silenceResponse struct {
	ID        string            `json:"id"`
	ServiceID string            `json:"service_id,omitempty"`
	Matchers  map[string]string `json:"matchers"`
	StartsAt  string            `json:"starts_at"`
	EndsAt    string            `json:"ends_at"`
	CreatedBy string            `json:"created_by"`
	Comment   string            `json:"comment"`
}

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
	if err := s.enqueueLiftSilence(r, row); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	before := s.suppressedIncidentIDs(r)
	if err := alert.ApplyActiveSilences(r.Context(), s.db); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	s.syncNewlySuppressedIncidents(r, before)
	writeJSON(w, http.StatusCreated, silenceDetail(row))
}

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
	if err := s.enqueueLiftSilence(r, row); err != nil {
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
	writeJSON(w, http.StatusOK, silenceDetail(row))
}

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

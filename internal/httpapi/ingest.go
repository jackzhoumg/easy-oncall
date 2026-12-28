package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/ingest"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

func (s *Server) handleWebhookIngest(w http.ResponseWriter, r *http.Request) {
	s.handleIngest(w, r, "webhook")
}

func (s *Server) handleAlertmanagerIngest(w http.ResponseWriter, r *http.Request) {
	s.handleIngest(w, r, "alertmanager")
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request, wantType string) {
	integration, ok := s.authenticateIntegration(w, r)
	if !ok {
		return
	}
	if !integration.Enabled || integration.Type != wantType {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var payload any
	if err := decodeJSON(r, &payload); err != nil {
		if errors.Is(err, errBodyTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}

	var events []ingest.Event
	if wantType == "webhook" {
		ev, err := ingest.NormalizeWebhook(payload)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_event")
			return
		}
		events = []ingest.Event{ev}
	} else {
		normalized, err := ingest.NormalizeAlertmanager(payload)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_event")
			return
		}
		events = normalized
	}

	for _, ev := range events {
		if err := s.persistAlert(r, integration, ev, wantType); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) authenticateIntegration(w http.ResponseWriter, r *http.Request) (sqlc.Integration, bool) {
	key := integrationKey(r)
	if key == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return sqlc.Integration{}, false
	}
	row, err := s.queries.GetIntegrationByKeyHash(r.Context(), auth.HashToken(key))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return sqlc.Integration{}, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return sqlc.Integration{}, false
	}
	return row, true
}

func integrationKey(r *http.Request) string {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(authz) >= len(prefix) && strings.EqualFold(authz[:len(prefix)], prefix) {
		if token := strings.TrimSpace(authz[len(prefix):]); token != "" {
			return token
		}
	}
	return strings.TrimSpace(r.PathValue("key"))
}

func (s *Server) persistAlert(r *http.Request, integration sqlc.Integration, ev ingest.Event, source string) error {
	if ev.EventID != "" {
		_, err := s.queries.GetAlertByIntegrationEventID(r.Context(), sqlc.GetAlertByIntegrationEventIDParams{
			IntegrationID: integration.ID,
			EventID:       pgtype.Text{String: ev.EventID, Valid: true},
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}

	svc, err := s.routeService(r, integration, ev)
	if err != nil {
		return err
	}

	fingerprint := ev.Fingerprint
	if fingerprint == "" {
		title := ev.Title
		if source == "alertmanager" && ev.AlertName != "" {
			title = ev.AlertName
		}
		fingerprint = ingest.Fingerprint(svc.Name, title, ev.Labels, svc.IgnoreLabels)
	}

	labels, err := json.Marshal(ev.Labels)
	if err != nil {
		return err
	}
	annotations, err := json.Marshal(ev.Annotations)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	startsAt := ev.StartsAt
	if startsAt.IsZero() {
		startsAt = now
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		return err
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	alert, err := q.CreateAlert(r.Context(), sqlc.CreateAlertParams{
		IntegrationID: integration.ID,
		EventID:       optionalText(ev.EventID),
		Fingerprint:   fingerprint,
		ServiceID:     svc.ID,
		Title:         ev.Title,
		Severity:      ev.Severity,
		Status:        ev.Status,
		Labels:        labels,
		Annotations:   annotations,
		StartsAt:      pgtype.Timestamptz{Time: startsAt, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if isUniqueViolation(err) && ev.EventID != "" {
			return nil
		}
		return err
	}

	payload, err := json.Marshal(map[string]string{"alert_id": formatUUID(alert.ID)})
	if err != nil {
		return err
	}
	if _, err := q.CreateJob(r.Context(), sqlc.CreateJobParams{
		Kind:      "process_alert",
		Payload:   payload,
		RunAt:     pgtype.Timestamptz{Time: now, Valid: true},
		UniqueKey: pgtype.Text{},
	}); err != nil {
		return err
	}
	return tx.Commit(r.Context())
}

func (s *Server) routeService(r *http.Request, integration sqlc.Integration, ev ingest.Event) (sqlc.Service, error) {
	name := strings.TrimSpace(ev.Service)
	if name == "" {
		name = strings.TrimSpace(ev.Labels["service"])
	}
	if name != "" {
		svc, err := s.queries.GetServiceByName(r.Context(), name)
		if err == nil {
			return svc, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Service{}, err
		}
		return s.queries.GetServiceByName(r.Context(), unroutedServiceName)
	}
	if integration.DefaultServiceID.Valid {
		svc, err := s.queries.GetService(r.Context(), integration.DefaultServiceID)
		if err == nil {
			return svc, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Service{}, err
		}
	}
	return s.queries.GetServiceByName(r.Context(), unroutedServiceName)
}

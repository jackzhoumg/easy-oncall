package alert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	defaultAggregateWindow = 300
	stormThreshold         = 20
	stormWindow            = time.Minute
	reopenWindow           = 24 * time.Hour
	stormTitle             = "告警风暴"
	stormFingerprint       = "__storm__"
)

type Processor struct {
	db      *store.DB
	queries *sqlc.Queries
	now     func() time.Time
}

func NewProcessor(db *store.DB) *Processor {
	return &Processor{
		db:      db,
		queries: sqlc.New(db),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func Process(ctx context.Context, db *store.DB, alertID string) (string, error) {
	return NewProcessor(db).Process(ctx, alertID)
}

func LiftExpiredSuppressions(ctx context.Context, db *store.DB) error {
	return NewProcessor(db).LiftExpiredSuppressions(ctx)
}

func ApplyActiveSilences(ctx context.Context, db *store.DB) error {
	return NewProcessor(db).ApplyActiveSilences(ctx)
}

func (p *Processor) Process(ctx context.Context, alertID string) (string, error) {
	id, err := parseUUID(alertID)
	if err != nil {
		return "", err
	}

	tx, err := p.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)

	alert, err := q.GetAlert(ctx, id)
	if err != nil {
		return "", err
	}

	if _, err := q.LockService(ctx, alert.ServiceID); err != nil {
		return "", err
	}

	if existing, err := q.GetIncidentIDByAlertID(ctx, alert.ID); err == nil {
		if err := tx.Commit(ctx); err != nil {
			return "", err
		}
		return formatUUID(existing), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	now := p.now()
	var incidentID pgtype.UUID
	if alert.Status == "resolved" {
		incidentID, err = p.recover(ctx, q, alert, now)
	} else {
		incidentID, err = p.processFiring(ctx, q, alert, now)
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return formatUUID(incidentID), nil
}

func (p *Processor) LiftExpiredSuppressions(ctx context.Context) error {
	now := p.now()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)

	incidents, err := q.ListSuppressedIncidents(ctx)
	if err != nil {
		return err
	}
	for _, inc := range incidents {
		alerts, err := q.ListAlertsByIncident(ctx, inc.ID)
		if err != nil {
			return err
		}
		var firingAlert pgtype.UUID
		stillSilenced := false
		for _, item := range alerts {
			if item.Status != "firing" {
				continue
			}
			if !firingAlert.Valid {
				firingAlert = item.ID
			}
			silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
			if err != nil {
				return err
			}
			if silenced {
				stillSilenced = true
				break
			}
		}
		if !firingAlert.Valid || stillSilenced {
			continue
		}
		if _, err := q.LiftSuppressedIncident(ctx, sqlc.LiftSuppressedIncidentParams{
			ID:        inc.ID,
			UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "unsuppressed", firingAlert); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Processor) processFiring(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, now time.Time) (pgtype.UUID, error) {
	labels := decodeLabels(alert.Labels)
	alertName := strings.TrimSpace(labels["alertname"])

	silenced, err := p.matchesSilence(ctx, q, alert, labels, now)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if silenced {
		return p.suppress(ctx, q, alert, alertName, now)
	}

	if inc, err := q.GetOpenIncidentByFingerprint(ctx, sqlc.GetOpenIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
	}); err == nil {
		return p.attach(ctx, q, inc, alert, now, "deduped")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}

	if alertName != "" {
		svc, err := q.GetService(ctx, alert.ServiceID)
		if err != nil {
			return pgtype.UUID{}, err
		}
		window := svc.AggregateWindowSeconds
		if window <= 0 {
			window = defaultAggregateWindow
		}
		since := now.Add(-time.Duration(window) * time.Second)
		if inc, err := q.GetOpenIncidentByAlertName(ctx, sqlc.GetOpenIncidentByAlertNameParams{
			ServiceID: alert.ServiceID,
			AlertName: pgtype.Text{String: alertName, Valid: true},
			CreatedAt: pgtype.Timestamptz{Time: since, Valid: true},
		}); err == nil {
			return p.attach(ctx, q, inc, alert, now, "aggregated")
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, err
		}
	}

	recent, err := q.CountRecentIncidentsByService(ctx, sqlc.CountRecentIncidentsByServiceParams{
		ServiceID: alert.ServiceID,
		CreatedAt: pgtype.Timestamptz{Time: now.Add(-stormWindow), Valid: true},
	})
	if err != nil {
		return pgtype.UUID{}, err
	}
	if recent > stormThreshold {
		return p.joinStorm(ctx, q, alert, alertName, now)
	}

	if inc, err := q.GetRecentlyResolvedIncidentByFingerprint(ctx, sqlc.GetRecentlyResolvedIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
		ResolvedAt:  pgtype.Timestamptz{Time: now.Add(-reopenWindow), Valid: true},
	}); err == nil {
		return p.reopen(ctx, q, inc, alert, now)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}

	return p.createIncident(ctx, q, alert, alertName, "Triggered", alert.Fingerprint, alert.Title, now, "triggered")
}

func (p *Processor) recover(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, now time.Time) (pgtype.UUID, error) {
	ts := pgtype.Timestamptz{Time: now, Valid: true}
	if _, err := q.MarkFiringAlertsResolved(ctx, sqlc.MarkFiringAlertsResolvedParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
		LastSeenAt:  ts,
	}); err != nil {
		return pgtype.UUID{}, err
	}

	inc, err := q.GetLatestIncidentByFingerprint(ctx, sqlc.GetLatestIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, nil
		}
		return pgtype.UUID{}, err
	}

	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}

	alerts, err := q.ListAlertsByIncident(ctx, inc.ID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	for _, item := range alerts {
		if item.Status == "firing" {
			return inc.ID, p.writeEvent(ctx, q, inc.ID, "alert_resolved", alert.ID)
		}
	}

	switch inc.Status {
	case "Triggered", "Suppressed":
		if _, err := q.AutoResolveIncident(ctx, sqlc.AutoResolveIncidentParams{
			ID:         inc.ID,
			ResolvedAt: ts,
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "auto_resolved", alert.ID); err != nil {
			return pgtype.UUID{}, err
		}
	case "Acknowledged", "Snoozed":
		if _, err := q.MarkIncidentMonitorRecovered(ctx, sqlc.MarkIncidentMonitorRecoveredParams{
			ID:        inc.ID,
			UpdatedAt: ts,
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "monitor_recovered", alert.ID); err != nil {
			return pgtype.UUID{}, err
		}
	}
	return inc.ID, nil
}

func (p *Processor) matchesSilence(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, labels map[string]string, now time.Time) (bool, error) {
	rows, err := q.ListActiveSilences(ctx, pgtype.Timestamptz{Time: now, Valid: true})
	if err != nil {
		return false, err
	}
	for _, silence := range rows {
		if silence.ServiceID.Valid && silence.ServiceID != alert.ServiceID {
			continue
		}
		if matchersMatch(silence.Matchers, labels, alert) {
			return true, nil
		}
	}
	return false, nil
}

func (p *Processor) suppress(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, alertName string, now time.Time) (pgtype.UUID, error) {
	inc, err := q.GetOpenIncidentByFingerprint(ctx, sqlc.GetOpenIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}
	if err == nil {
		if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
			IncidentID: inc.ID,
			AlertID:    alert.ID,
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if _, err := q.TouchIncidentOccurrence(ctx, sqlc.TouchIncidentOccurrenceParams{
			ID:        inc.ID,
			Title:     alert.Title,
			Severity:  alert.Severity,
			UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "silence_hit", alert.ID); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.maybeSuppressIncident(ctx, q, inc, alert, now); err != nil {
			return pgtype.UUID{}, err
		}
		return inc.ID, nil
	}
	return p.createIncident(ctx, q, alert, alertName, "Suppressed", alert.Fingerprint, alert.Title, now, "suppressed")
}

func (p *Processor) attach(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, alert sqlc.Alert, now time.Time, action string) (pgtype.UUID, error) {
	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := q.TouchIncidentOccurrence(ctx, sqlc.TouchIncidentOccurrenceParams{
		ID:        inc.ID,
		Title:     alert.Title,
		Severity:  alert.Severity,
		UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return pgtype.UUID{}, err
	}
	if inc.Status == "Suppressed" {
		silenced, err := p.anyFiringAlertSilenced(ctx, q, inc.ID, now)
		if err != nil {
			return pgtype.UUID{}, err
		}
		if !silenced {
			if _, err := q.LiftSuppressedIncident(ctx, sqlc.LiftSuppressedIncidentParams{
				ID:        inc.ID,
				UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
			}); err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return pgtype.UUID{}, err
				}
			} else if err := p.writeEvent(ctx, q, inc.ID, "unsuppressed", alert.ID); err != nil {
				return pgtype.UUID{}, err
			}
		}
	}
	return inc.ID, p.writeEvent(ctx, q, inc.ID, action, alert.ID)
}

func (p *Processor) maybeSuppressIncident(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, alert sqlc.Alert, now time.Time) error {
	if inc.Status != "Triggered" {
		return nil
	}
	allSilenced, err := p.allFiringAlertsSilenced(ctx, q, inc.ID, now)
	if err != nil {
		return err
	}
	if !allSilenced {
		return nil
	}
	if _, err := q.SuppressIncident(ctx, sqlc.SuppressIncidentParams{
		ID:        inc.ID,
		Title:     alert.Title,
		Severity:  alert.Severity,
		UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	return p.writeEvent(ctx, q, inc.ID, "suppressed", alert.ID)
}

func (p *Processor) allFiringAlertsSilenced(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID, now time.Time) (bool, error) {
	alerts, err := q.ListAlertsByIncident(ctx, incidentID)
	if err != nil {
		return false, err
	}
	sawFiring := false
	for _, item := range alerts {
		if item.Status != "firing" {
			continue
		}
		sawFiring = true
		silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
		if err != nil {
			return false, err
		}
		if !silenced {
			return false, nil
		}
	}
	return sawFiring, nil
}

func (p *Processor) anyFiringAlertSilenced(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID, now time.Time) (bool, error) {
	alerts, err := q.ListAlertsByIncident(ctx, incidentID)
	if err != nil {
		return false, err
	}
	for _, item := range alerts {
		if item.Status != "firing" {
			continue
		}
		silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
		if err != nil {
			return false, err
		}
		if silenced {
			return true, nil
		}
	}
	return false, nil
}

func (p *Processor) ApplyActiveSilences(ctx context.Context) error {
	now := p.now()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)

	incidents, err := q.ListOpenIncidents(ctx)
	if err != nil {
		return err
	}
	for _, inc := range incidents {
		alerts, err := q.ListAlertsByIncident(ctx, inc.ID)
		if err != nil {
			return err
		}
		var hit sqlc.Alert
		matched := false
		for _, item := range alerts {
			if item.Status != "firing" {
				continue
			}
			silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
			if err != nil {
				return err
			}
			if silenced {
				hit = item
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if err := p.writeEvent(ctx, q, inc.ID, "silence_hit", hit.ID); err != nil {
			return err
		}
		if err := p.maybeSuppressIncident(ctx, q, inc, hit, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Processor) joinStorm(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, alertName string, now time.Time) (pgtype.UUID, error) {
	inc, err := q.GetOpenStormIncident(ctx, alert.ServiceID)
	if err == nil {
		return p.attach(ctx, q, inc, alert, now, "storm")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}
	return p.createIncident(ctx, q, alert, alertName, "Triggered", stormFingerprint, stormTitle, now, "storm")
}

func (p *Processor) reopen(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, alert sqlc.Alert, now time.Time) (pgtype.UUID, error) {
	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := q.ReopenIncident(ctx, sqlc.ReopenIncidentParams{
		ID:        inc.ID,
		Title:     alert.Title,
		Severity:  alert.Severity,
		UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return pgtype.UUID{}, err
	}
	return inc.ID, p.writeEvent(ctx, q, inc.ID, "reopened", alert.ID)
}

func (p *Processor) createIncident(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, alertName, status, fingerprint, title string, now time.Time, action string) (pgtype.UUID, error) {
	var name pgtype.Text
	if alertName != "" && title != stormTitle {
		name = pgtype.Text{String: alertName, Valid: true}
	}
	ts := pgtype.Timestamptz{Time: now, Valid: true}
	inc, err := q.CreateIncident(ctx, sqlc.CreateIncidentParams{
		ServiceID:       alert.ServiceID,
		Fingerprint:     fingerprint,
		AlertName:       name,
		Title:           title,
		Severity:        alert.Severity,
		Status:          status,
		OccurrenceCount: 1,
		CreatedAt:       ts,
		UpdatedAt:       ts,
	})
	if err != nil {
		return pgtype.UUID{}, err
	}
	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}
	return inc.ID, p.writeEvent(ctx, q, inc.ID, action, alert.ID)
}

func (p *Processor) writeEvent(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID, action string, alertID pgtype.UUID) error {
	detail, err := json.Marshal(map[string]string{"alert_id": formatUUID(alertID)})
	if err != nil {
		return err
	}
	_, err = q.CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		ActorID:    pgtype.UUID{},
		Source:     "system",
		Action:     action,
		Detail:     detail,
	})
	return err
}

func decodeLabels(raw []byte) map[string]string {
	labels := map[string]string{}
	if len(raw) == 0 {
		return labels
	}
	_ = json.Unmarshal(raw, &labels)
	if labels == nil {
		return map[string]string{}
	}
	return labels
}

func matchersMatch(raw []byte, labels map[string]string, alert sqlc.Alert) bool {
	if len(raw) == 0 {
		return true
	}
	var matchers map[string]any
	if err := json.Unmarshal(raw, &matchers); err != nil {
		return false
	}
	for key, want := range matchers {
		got := labels[key]
		switch key {
		case "fingerprint":
			got = alert.Fingerprint
		case "title":
			got = alert.Title
		case "severity":
			got = alert.Severity
		}
		if fmt.Sprint(want) != got {
			return false
		}
	}
	return true
}

func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

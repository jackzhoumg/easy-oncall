package escalate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/alert"
	"github.com/jackzhoumg/easy-oncall/internal/jobs"
	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	defaultWaitSeconds        = 300
	defaultAckTimeoutSeconds  = 1800
	defaultAckEscalateSeconds = 900
	retryDelay                = 5 * time.Second
)

var defaultEngine *Engine

type Notifier interface {
	HandleNotify(ctx context.Context, payload json.RawMessage, attempts int) error
	RetryDelay(attempts int) time.Duration
	SyncIncident(ctx context.Context, incidentID string) error
}

type Engine struct {
	db       *store.DB
	queries  *sqlc.Queries
	queue    *jobs.Queue
	now      func() time.Time
	notifier Notifier
}

func (e *Engine) SetNotifier(n Notifier) {
	e.notifier = n
}

type jobPayload struct {
	IncidentID string `json:"incident_id"`
	AlertID    string `json:"alert_id"`
	SilenceID  string `json:"silence_id"`
	UserID     string `json:"user_id"`
	Step       int    `json:"step"`
	Loop       int    `json:"loop"`
	Cycle      int    `json:"cycle"`
	Reason     string `json:"reason"`
}

func NewEngine(db *store.DB) *Engine {
	e := &Engine{
		db:      db,
		queries: sqlc.New(db),
		queue:   jobs.New(db),
		now:     func() time.Time { return time.Now().UTC() },
	}
	defaultEngine = e
	return e
}

func NotifyStep(ctx context.Context, incidentID string, step int) error {
	if defaultEngine == nil {
		return errors.New("escalate engine is not initialized")
	}
	return defaultEngine.NotifyStep(ctx, incidentID, step)
}

func (e *Engine) NotifyStep(ctx context.Context, incidentID string, step int) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		return err
	}
	cycle, loop, err := e.currentCycleLoop(ctx, inc.ID, step)
	if err != nil {
		return err
	}
	return e.notifyStep(ctx, inc, policy, steps, step, loop, cycle, "escalate")
}

func (e *Engine) Start(ctx context.Context, incidentID string) error {
	return e.MaybeStart(ctx, incidentID)
}

func (e *Engine) MaybeStart(ctx context.Context, incidentID string) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		return err
	}
	if inc.Status != "Triggered" {
		return nil
	}
	needed, err := e.needsStart(ctx, inc.ID)
	if err != nil {
		return err
	}
	if !needed {
		return nil
	}
	cycle, err := e.nextCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if err := e.notifyStep(ctx, inc, policy, steps, 1, 0, cycle, "triggered"); err != nil {
		return err
	}
	if err := e.scheduleAfterStep(ctx, inc, policy, steps, 1, 0, cycle); err != nil {
		return err
	}
	return e.writeEvent(ctx, inc.ID, "escalation_started", map[string]any{"cycle": cycle})
}

func (e *Engine) MaybeStartOpen(ctx context.Context) error {
	rows, err := e.db.Query(ctx, `select id from incidents where status = 'Triggered'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, formatUUID(id))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := e.MaybeStart(ctx, id); err != nil {
			return err
		}
	}
	return e.maybeEnqueueMissingAckTimeouts(ctx)
}

func (e *Engine) maybeEnqueueMissingAckTimeouts(ctx context.Context) error {
	rows, err := e.db.Query(ctx, `select id from incidents where status = 'Acknowledged'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, formatUUID(id))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := e.ensureAckTimeout(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) ensureAckTimeout(ctx context.Context, incidentID string) error {
	inc, _, _, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	var pending int
	if err := e.db.QueryRow(ctx, `
		select count(*) from jobs
		where kind in ('ack_timeout', 'ack_escalate')
		  and payload->>'incident_id' = $1
	`, incidentID).Scan(&pending); err != nil {
		return err
	}
	if pending > 0 {
		return nil
	}
	already, err := e.alreadyNotified(ctx, inc.ID, 0, 0, cycle, "ack_timeout")
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	return e.OnAck(ctx, incidentID)
}

func (e *Engine) OnAck(ctx context.Context, incidentID string) error {
	inc, policy, _, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	timeout := policy.AckTimeoutSeconds
	if timeout <= 0 {
		timeout = defaultAckTimeoutSeconds
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	runAt := e.now().Add(time.Duration(timeout) * time.Second)
	if inc.AcknowledgedAt.Valid {
		runAt = inc.AcknowledgedAt.Time.UTC().Add(time.Duration(timeout) * time.Second)
		if !runAt.After(e.now()) {
			runAt = e.now()
		}
	}
	return e.queue.Enqueue(ctx, "ack_timeout", fmt.Sprintf("ack_timeout:%s:c%d", incidentID, cycle), map[string]any{
		"incident_id": incidentID,
		"cycle":       cycle,
	}, runAt)
}

func (e *Engine) Drain(ctx context.Context) error {
	for {
		n, err := e.DrainOnce(ctx, 20)
		if err != nil {
			return err
		}
		if n == 0 {
			return e.MaybeStartOpen(ctx)
		}
	}
}

func (e *Engine) DrainOnce(ctx context.Context, limit int) (int, error) {
	claimed, err := e.queue.ClaimDue(ctx, limit)
	if err != nil {
		return 0, err
	}
	for i, job := range claimed {
		if err := e.HandleJob(ctx, job); err != nil {
			delay := retryDelay
			if job.Kind == "notify" && e.notifier != nil {
				delay = e.notifier.RetryDelay(job.Attempts)
			}
			if err := e.queue.Fail(ctx, job.ID, err.Error(), e.now().Add(delay)); err != nil {
				_ = e.queue.Unlock(ctx, job.ID)
			}
			continue
		}
		if err := e.queue.Complete(ctx, job.ID); err != nil {
			e.unlockClaimed(ctx, claimed[i:])
			return len(claimed), err
		}
	}
	return len(claimed), nil
}

func (e *Engine) syncIncident(ctx context.Context, incidentID string) {
	if e.notifier == nil || incidentID == "" {
		return
	}
	_ = e.notifier.SyncIncident(ctx, incidentID)
}

func (e *Engine) CancelSuppressedNotifyWork(ctx context.Context, incidentID string) error {
	return e.cancelSuppressedNotifyWork(ctx, incidentID)
}

func (e *Engine) cancelSuppressedNotifyWork(ctx context.Context, incidentID string) error {
	if incidentID == "" {
		return nil
	}
	inc, err := e.getIncident(ctx, incidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Suppressed" {
		return nil
	}
	_, err = e.db.Exec(ctx, `
		delete from jobs
		where payload->>'incident_id' = $1
		  and locked_at is null
		  and kind in ('notify', 'escalate')
	`, incidentID)
	return err
}

func (e *Engine) incidentStatusForAlert(ctx context.Context, alertID string) (string, string) {
	id, err := parseUUID(alertID)
	if err != nil {
		return "", ""
	}
	alertRow, err := e.queries.GetAlert(ctx, id)
	if err != nil {
		return "", ""
	}
	if existing, err := e.queries.GetIncidentIDByAlertID(ctx, alertRow.ID); err == nil {
		inc, getErr := e.queries.GetIncident(ctx, existing)
		if getErr != nil {
			return formatUUID(existing), ""
		}
		return formatUUID(inc.ID), inc.Status
	}
	inc, err := e.queries.GetLatestIncidentByFingerprint(ctx, sqlc.GetLatestIncidentByFingerprintParams{
		ServiceID:   alertRow.ServiceID,
		Fingerprint: alertRow.Fingerprint,
	})
	if err != nil {
		inc, err = e.queries.GetOpenIncidentByFingerprint(ctx, sqlc.GetOpenIncidentByFingerprintParams{
			ServiceID:   alertRow.ServiceID,
			Fingerprint: alertRow.Fingerprint,
		})
		if err != nil {
			return "", ""
		}
	}
	return formatUUID(inc.ID), inc.Status
}

func (e *Engine) syncIfStatusChanged(ctx context.Context, incidentID, prevID, prevStatus string) {
	if incidentID == "" {
		return
	}
	inc, err := e.getIncident(ctx, incidentID)
	if err != nil {
		return
	}
	if prevStatus == "" {
		return
	}
	if prevID != "" && prevID != incidentID {
		e.syncIncident(ctx, incidentID)
		return
	}
	if prevStatus != inc.Status {
		e.syncIncident(ctx, incidentID)
	}
}

func (e *Engine) suppressedIncidentIDs(ctx context.Context) map[string]struct{} {
	out := map[string]struct{}{}
	rows, err := e.queries.ListSuppressedIncidents(ctx)
	if err != nil {
		return out
	}
	for _, inc := range rows {
		out[formatUUID(inc.ID)] = struct{}{}
	}
	return out
}

func (e *Engine) syncLiftedIncidents(ctx context.Context, before map[string]struct{}) {
	for id := range before {
		inc, err := e.getIncident(ctx, id)
		if err != nil {
			continue
		}
		if inc.Status != "Suppressed" {
			e.syncIncident(ctx, id)
		}
	}
}

func (e *Engine) unlockClaimed(ctx context.Context, claimed []jobs.Job) {
	for _, job := range claimed {
		_ = e.queue.Unlock(ctx, job.ID)
	}
}

func (e *Engine) HandleJob(ctx context.Context, job jobs.Job) error {
	var payload jobPayload
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return err
		}
	}
	switch job.Kind {
	case "process_alert":
		if payload.AlertID == "" {
			return errors.New("process_alert missing alert_id")
		}
		prevID, prevStatus := e.incidentStatusForAlert(ctx, payload.AlertID)
		incidentID, err := alert.Process(ctx, e.db, payload.AlertID)
		if err != nil {
			return err
		}
		if incidentID == "" {
			return nil
		}
		e.syncIfStatusChanged(ctx, incidentID, prevID, prevStatus)
		if err := e.cancelSuppressedNotifyWork(ctx, incidentID); err != nil {
			return err
		}
		return e.MaybeStart(ctx, incidentID)
	case "lift_silence":
		before := e.suppressedIncidentIDs(ctx)
		if err := alert.LiftExpiredSuppressions(ctx, e.db); err != nil {
			return err
		}
		e.syncLiftedIncidents(ctx, before)
		if err := e.MaybeStartOpen(ctx); err != nil {
			return err
		}
		return e.keepLiftSilenceIfNotDue(ctx, job, payload)
	case "escalate":
		return e.handleEscalate(ctx, payload)
	case "snooze":
		if err := e.handleSnooze(ctx, job, payload); err != nil {
			return err
		}
		e.syncIncident(ctx, payload.IncidentID)
		return nil
	case "ack_timeout":
		return e.handleAckTimeout(ctx, payload)
	case "ack_escalate":
		return e.handleAckEscalate(ctx, payload)
	case "notify":
		if e.notifier == nil {
			return nil
		}
		return e.notifier.HandleNotify(ctx, job.Payload, job.Attempts)
	default:
		return fmt.Errorf("unknown job kind %s", job.Kind)
	}
}

func (e *Engine) handleEscalate(ctx context.Context, payload jobPayload) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Triggered" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if payload.Cycle != cycle {
		return nil
	}
	stale, err := e.cycleInvalidated(ctx, inc.ID)
	if err != nil {
		return err
	}
	if stale {
		return nil
	}
	step := payload.Step
	if step <= 0 {
		step = 1
	}
	if err := e.notifyStep(ctx, inc, policy, steps, step, payload.Loop, payload.Cycle, "escalate"); err != nil {
		return err
	}
	return e.scheduleAfterStep(ctx, inc, policy, steps, step, payload.Loop, payload.Cycle)
}

func (e *Engine) handleSnooze(ctx context.Context, job jobs.Job, payload jobPayload) error {
	inc, err := e.getIncident(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Snoozed" && inc.Status != "Triggered" {
		return nil
	}
	if inc.Status == "Snoozed" {
		if !snoozeDue(inc, e.now()) {
			return e.rescheduleSnoozeJob(ctx, job, inc)
		}
		updated, err := e.expireSnooze(ctx, inc.ID)
		if err != nil {
			return err
		}
		inc, err = e.getIncident(ctx, payload.IncidentID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		if inc.Status == "Snoozed" {
			return e.rescheduleSnoozeJob(ctx, job, inc)
		}
		if !updated && inc.Status != "Triggered" {
			return nil
		}
		if inc.Status != "Triggered" {
			return nil
		}
	}
	expired, err := e.hasEvent(ctx, inc.ID, "snooze_expired")
	if err != nil {
		return err
	}
	if !expired {
		if err := e.writeEvent(ctx, inc.ID, "snooze_expired", map[string]any{}); err != nil {
			return err
		}
	}
	already, err := e.snoozeExpiryAlreadyNotified(ctx, inc.ID)
	if err != nil {
		return err
	}
	if already {
		return e.MaybeStart(ctx, payload.IncidentID)
	}
	_, _, steps, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		return err
	}
	users, err := e.snoozeExpiryUsers(ctx, inc, steps)
	if err != nil {
		return err
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if err := e.notifyUsers(ctx, inc, users, 0, 0, cycle, "snooze_expired"); err != nil {
		return err
	}
	return e.MaybeStart(ctx, payload.IncidentID)
}

func snoozeDue(inc sqlc.Incident, now time.Time) bool {
	return inc.SnoozedUntil.Valid && !inc.SnoozedUntil.Time.After(now)
}

func (e *Engine) rescheduleSnoozeJob(ctx context.Context, job jobs.Job, inc sqlc.Incident) error {
	if job.ID == "" {
		return nil
	}
	runAt := e.now().Add(retryDelay)
	if inc.SnoozedUntil.Valid {
		runAt = inc.SnoozedUntil.Time.UTC()
	}
	return e.queue.Reschedule(ctx, job.ID, runAt)
}

func (e *Engine) keepLiftSilenceIfNotDue(ctx context.Context, job jobs.Job, payload jobPayload) error {
	if payload.SilenceID == "" {
		return nil
	}
	id, err := parseUUID(payload.SilenceID)
	if err != nil {
		return nil
	}
	silence, err := e.queries.GetSilence(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if silence.EndsAt.Valid && silence.EndsAt.Time.After(e.now()) {
		if job.ID == "" {
			return nil
		}
		return e.queue.Reschedule(ctx, job.ID, silence.EndsAt.Time.UTC())
	}
	return nil
}

func (e *Engine) expireSnooze(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	tx, err := e.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		update incidents
		set status = 'Triggered',
		    snoozed_until = null,
		    updated_at = $2,
		    version = version + 1
		where id = $1 and status = 'Snoozed'
		  and snoozed_until is not null
		  and snoozed_until <= $2
	`, incidentID, e.now())
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	raw, err := json.Marshal(map[string]any{})
	if err != nil {
		return false, err
	}
	if _, err := e.queries.WithTx(tx).CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		Source:     "system",
		Action:     "snooze_expired",
		Detail:     raw,
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (e *Engine) handleAckTimeout(ctx context.Context, payload jobPayload) error {
	inc, policy, _, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if payload.Cycle != cycle {
		return nil
	}
	var users []string
	if inc.AssigneeID.Valid {
		users = []string{formatUUID(inc.AssigneeID)}
	}
	if err := e.notifyUsers(ctx, inc, users, 0, 0, payload.Cycle, "ack_timeout"); err != nil {
		return err
	}
	wait := policy.AckEscalateSeconds
	if wait <= 0 {
		wait = defaultAckEscalateSeconds
	}
	return e.queue.Enqueue(ctx, "ack_escalate", fmt.Sprintf("ack_escalate:%s:c%d", payload.IncidentID, payload.Cycle), map[string]any{
		"incident_id": payload.IncidentID,
		"cycle":       payload.Cycle,
	}, e.now().Add(time.Duration(wait)*time.Second))
}

func (e *Engine) handleAckEscalate(ctx context.Context, payload jobPayload) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if payload.Cycle != cycle {
		return nil
	}
	last := lastStepOrder(steps)
	return e.notifyStep(ctx, inc, policy, steps, last, 0, payload.Cycle, "ack_escalate")
}

func (e *Engine) scheduleAfterStep(ctx context.Context, inc sqlc.Incident, policy sqlc.EscalationPolicy, steps []sqlc.EscalationStep, step, loop, cycle int) error {
	if inc.Status != "Triggered" {
		return nil
	}
	wait := waitForStep(steps, step)
	nextStep, nextLoop, ok := nextEscalation(steps, policy, step, loop)
	if !ok {
		already, err := e.hasEvent(ctx, inc.ID, "escalation_exhausted")
		if err != nil {
			return err
		}
		if already {
			return nil
		}
		return e.writeEvent(ctx, inc.ID, "escalation_exhausted", map[string]any{
			"step":  step,
			"loop":  loop,
			"cycle": cycle,
		})
	}
	incidentID := formatUUID(inc.ID)
	return e.queue.Enqueue(ctx, "escalate", fmt.Sprintf("escalate:%s:c%d:l%d:s%d", incidentID, cycle, nextLoop, nextStep), map[string]any{
		"incident_id": incidentID,
		"step":        nextStep,
		"loop":        nextLoop,
		"cycle":       cycle,
	}, e.now().Add(time.Duration(wait)*time.Second))
}

func nextEscalation(steps []sqlc.EscalationStep, policy sqlc.EscalationPolicy, step, loop int) (int, int, bool) {
	last := lastStepOrder(steps)
	if step < last {
		return step + 1, loop, true
	}
	if loop == 0 && policy.LoopLastLevel {
		return firstStepOrder(steps), 1, true
	}
	return 0, 0, false
}

func (e *Engine) notifyStep(ctx context.Context, inc sqlc.Incident, policy sqlc.EscalationPolicy, steps []sqlc.EscalationStep, step, loop, cycle int, reason string) error {
	users, err := e.resolveStepUsers(ctx, steps, step)
	if err != nil {
		return err
	}
	return e.notifyUsers(ctx, inc, users, step, loop, cycle, reason)
}

func (e *Engine) notifyUsers(ctx context.Context, inc sqlc.Incident, users []string, step, loop, cycle int, reason string) error {
	unique := dedup(users)
	incidentID := formatUUID(inc.ID)
	if len(unique) == 0 {
		alreadyMissing, err := e.hasEvent(ctx, inc.ID, "no_notify_target")
		if err != nil {
			return err
		}
		if !alreadyMissing {
			if err := e.writeEvent(ctx, inc.ID, "no_notify_target", map[string]any{
				"step":   step,
				"loop":   loop,
				"cycle":  cycle,
				"reason": reason,
			}); err != nil {
				return err
			}
		}
		admins, err := e.adminNotifyUsers(ctx, inc)
		if err != nil {
			return err
		}
		unique = admins
		reason = "no_notify_target"
	}
	for _, userID := range unique {
		key := fmt.Sprintf("notify:%s:c%d:l%d:s%d:%s:%s", incidentID, cycle, loop, step, reason, userID)
		if err := e.queue.Enqueue(ctx, "notify", key, map[string]any{
			"incident_id": incidentID,
			"user_id":     userID,
			"step":        step,
			"loop":        loop,
			"cycle":       cycle,
			"reason":      reason,
		}, e.now()); err != nil {
			return err
		}
	}
	already, err := e.alreadyNotified(ctx, inc.ID, step, loop, cycle, reason)
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	return e.writeEvent(ctx, inc.ID, "notified", map[string]any{
		"step":     step,
		"loop":     loop,
		"cycle":    cycle,
		"reason":   reason,
		"user_ids": unique,
	})
}

func (e *Engine) adminNotifyUsers(ctx context.Context, inc sqlc.Incident) ([]string, error) {
	svc, err := e.queries.GetService(ctx, inc.ServiceID)
	if err != nil {
		return nil, err
	}
	policy, err := e.queries.GetEscalationPolicy(ctx, svc.EscalationPolicyID)
	if err != nil {
		return nil, err
	}
	if !policy.AppChannelID.Valid && !policy.GroupChannelID.Valid {
		builtin, berr := e.queries.GetBuiltinEscalationPolicy(ctx)
		if berr != nil {
			if errors.Is(berr, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, berr
		}
		if !builtin.AppChannelID.Valid && !builtin.GroupChannelID.Valid {
			return nil, nil
		}
	}
	ids, err := e.queries.ListAdminIDs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, formatUUID(id))
	}
	return out, nil
}

func (e *Engine) resolveStepUsers(ctx context.Context, steps []sqlc.EscalationStep, step int) ([]string, error) {
	var users []string
	for _, item := range steps {
		if int(item.StepOrder) != step {
			continue
		}
		resolved, err := e.resolveTarget(ctx, item.TargetType, item.TargetID)
		if err != nil {
			return nil, err
		}
		users = append(users, resolved...)
	}
	return dedup(users), nil
}

func (e *Engine) resolveTarget(ctx context.Context, targetType string, targetID pgtype.UUID) ([]string, error) {
	switch targetType {
	case "user":
		if _, err := e.queries.GetUserByID(ctx, targetID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
		return []string{formatUUID(targetID)}, nil
	case "team":
		ids, err := e.queries.ListTeamMemberIDs(ctx, targetID)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			out = append(out, formatUUID(id))
		}
		return out, nil
	case "schedule":
		row, err := e.queries.GetSchedule(ctx, targetID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
		overrides, err := e.queries.ListScheduleOverrides(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		userID, err := schedule.OnCall(toRotateSchedule(row), toRotateOverrides(overrides), e.now())
		if err != nil {
			return nil, nil
		}
		return []string{userID}, nil
	default:
		return nil, nil
	}
}

func (e *Engine) loadIncidentPolicy(ctx context.Context, incidentID string) (sqlc.Incident, sqlc.EscalationPolicy, []sqlc.EscalationStep, error) {
	inc, err := e.getIncident(ctx, incidentID)
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	svc, err := e.queries.GetService(ctx, inc.ServiceID)
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	policy, err := e.queries.GetEscalationPolicy(ctx, svc.EscalationPolicyID)
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	steps, err := e.queries.ListEscalationSteps(ctx, policy.ID)
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	return inc, policy, steps, nil
}

func (e *Engine) getIncident(ctx context.Context, incidentID string) (sqlc.Incident, error) {
	id, err := parseUUID(incidentID)
	if err != nil {
		return sqlc.Incident{}, err
	}
	return e.queries.GetIncident(ctx, id)
}

func (e *Engine) snoozeExpiryUsers(ctx context.Context, inc sqlc.Incident, steps []sqlc.EscalationStep) ([]string, error) {
	var users []string
	if inc.AssigneeID.Valid {
		users = append(users, formatUUID(inc.AssigneeID))
	}
	for _, step := range steps {
		if step.TargetType != "schedule" {
			continue
		}
		resolved, err := e.resolveTarget(ctx, step.TargetType, step.TargetID)
		if err != nil {
			return nil, err
		}
		users = append(users, resolved...)
	}
	return dedup(users), nil
}

func (e *Engine) cycleInvalidated(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	var lastStart, lastInvalid pgtype.Timestamptz
	err := e.db.QueryRow(ctx, `
		select
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'escalation_started'
		    order by created_at desc, id desc limit 1),
		  (select created_at from incident_events
		    where incident_id = $1 and action in ('unack', 'snooze_expired')
		    order by created_at desc, id desc limit 1)
	`, incidentID).Scan(&lastStart, &lastInvalid)
	if err != nil {
		return false, err
	}
	if !lastInvalid.Valid {
		return false, nil
	}
	if !lastStart.Valid {
		return true, nil
	}
	return !lastInvalid.Time.Before(lastStart.Time), nil
}

func (e *Engine) snoozeExpiryAlreadyNotified(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	var lastExpired, lastNotified pgtype.Timestamptz
	err := e.db.QueryRow(ctx, `
		select
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'snooze_expired'
		    order by created_at desc, id desc limit 1),
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'notified'
		      and coalesce(detail->>'reason', '') = 'snooze_expired'
		    order by created_at desc, id desc limit 1)
	`, incidentID).Scan(&lastExpired, &lastNotified)
	if err != nil {
		return false, err
	}
	if !lastExpired.Valid || !lastNotified.Valid {
		return false, nil
	}
	return !lastNotified.Time.Before(lastExpired.Time), nil
}

func (e *Engine) hasEvent(ctx context.Context, incidentID pgtype.UUID, action string) (bool, error) {
	var n int
	err := e.db.QueryRow(ctx, `
		select count(*) from incident_events
		where incident_id = $1 and action = $2
	`, incidentID, action).Scan(&n)
	return n > 0, err
}

func (e *Engine) needsStart(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	var lastTrigger, lastStart pgtype.Timestamptz
	err := e.db.QueryRow(ctx, `
		select
		  (select created_at from incident_events
		    where incident_id = $1
		      and (
		        action in ('triggered', 'create', 'reopened', 'unsuppressed', 'unack', 'snooze_expired')
		        or (
		          action = 'storm'
		          and not exists (
		            select 1 from incident_events started
		            where started.incident_id = $1
		              and started.action = 'escalation_started'
		          )
		        )
		      )
		    order by created_at desc, id desc limit 1),
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'escalation_started'
		    order by created_at desc, id desc limit 1)
	`, incidentID).Scan(&lastTrigger, &lastStart)
	if err != nil {
		return false, err
	}
	if !lastTrigger.Valid {
		return !lastStart.Valid, nil
	}
	if !lastStart.Valid {
		return true, nil
	}
	return lastTrigger.Time.After(lastStart.Time), nil
}

func (e *Engine) nextCycle(ctx context.Context, incidentID pgtype.UUID) (int, error) {
	n, err := e.currentCycle(ctx, incidentID)
	if err != nil {
		return 0, err
	}
	return n + 1, nil
}

func (e *Engine) currentCycle(ctx context.Context, incidentID pgtype.UUID) (int, error) {
	var n int
	err := e.db.QueryRow(ctx, `
		select count(*) from incident_events
		where incident_id = $1 and action = 'escalation_started'
	`, incidentID).Scan(&n)
	return n, err
}

func (e *Engine) currentCycleLoop(ctx context.Context, incidentID pgtype.UUID, step int) (int, int, error) {
	cycle, err := e.currentCycle(ctx, incidentID)
	if err != nil {
		return 0, 0, err
	}
	if cycle == 0 {
		cycle = 1
	}
	loop := 0
	var lastLoop pgtype.Int4
	_ = e.db.QueryRow(ctx, `
		select coalesce((detail->>'loop')::int, 0)
		from incident_events
		where incident_id = $1 and action = 'notified' and coalesce((detail->>'cycle')::int, 0) = $2
		order by created_at desc, id desc
		limit 1
	`, incidentID, cycle).Scan(&lastLoop)
	if lastLoop.Valid {
		loop = int(lastLoop.Int32)
	}
	_ = step
	return cycle, loop, nil
}

func (e *Engine) alreadyNotified(ctx context.Context, incidentID pgtype.UUID, step, loop, cycle int, reason string) (bool, error) {
	var n int
	err := e.db.QueryRow(ctx, `
		select count(*) from incident_events
		where incident_id = $1
		  and action = 'notified'
		  and coalesce((detail->>'step')::int, 0) = $2
		  and coalesce((detail->>'loop')::int, 0) = $3
		  and coalesce((detail->>'cycle')::int, 0) = $4
		  and coalesce(detail->>'reason', '') = $5
	`, incidentID, step, loop, cycle, reason).Scan(&n)
	return n > 0, err
}

func (e *Engine) writeEvent(ctx context.Context, incidentID pgtype.UUID, action string, detail map[string]any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = e.queries.CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		Source:     "system",
		Action:     action,
		Detail:     raw,
	})
	return err
}

func waitForStep(steps []sqlc.EscalationStep, step int) int32 {
	for _, item := range steps {
		if int(item.StepOrder) == step {
			if item.WaitSeconds > 0 {
				return item.WaitSeconds
			}
			return defaultWaitSeconds
		}
	}
	return defaultWaitSeconds
}

func lastStepOrder(steps []sqlc.EscalationStep) int {
	last := 0
	for _, item := range steps {
		if int(item.StepOrder) > last {
			last = int(item.StepOrder)
		}
	}
	if last == 0 {
		return 1
	}
	return last
}

func firstStepOrder(steps []sqlc.EscalationStep) int {
	first := 0
	for _, item := range steps {
		if first == 0 || int(item.StepOrder) < first {
			first = int(item.StepOrder)
		}
	}
	if first == 0 {
		return 1
	}
	return first
}

func dedup(users []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(users))
	for _, user := range users {
		if user == "" {
			continue
		}
		if _, ok := seen[user]; ok {
			continue
		}
		seen[user] = struct{}{}
		out = append(out, user)
	}
	return out
}

func toRotateSchedule(row sqlc.Schedule) schedule.Schedule {
	out := schedule.Schedule{
		Rotation:     row.Rotation,
		Participants: make([]string, 0, len(row.Participants)),
		StartsAt:     row.StartsAt.Time,
	}
	if row.IntervalHours.Valid {
		out.IntervalHours = int(row.IntervalHours.Int32)
	}
	for _, id := range row.Participants {
		out.Participants = append(out.Participants, formatUUID(id))
	}
	return out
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

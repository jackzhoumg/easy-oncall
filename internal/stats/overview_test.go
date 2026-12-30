package stats

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const testDBLockKey = 87236401
const testDSNEnv = "EASYONCALL_DATABASE_URL"

func TestNoiseReductionRatio(t *testing.T) {
	got := NoiseReduction(10, 4)
	if got != 0.6 {
		t.Fatalf("got %v", got)
	}
}

func TestNoiseReductionZeroAlerts(t *testing.T) {
	if got := NoiseReduction(0, 3); got != 0 {
		t.Fatalf("got %v, want 0", got)
	}
}

func TestOverviewEmptyWindowIsZero(t *testing.T) {
	h := newStatsHarness(t)
	got, err := Overview(context.Background(), h.db, Query{
		From: ts(h.now.Add(-7 * 24 * time.Hour)),
		To:   ts(h.now),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.AlertCount != 0 || got.IncidentCount != 0 || got.NoiseReduction != 0 {
		t.Fatalf("counts = %+v", got)
	}
	if got.MTTASeconds != 0 || got.MTTRSeconds != 0 || got.AckRate != 0 || got.EscalateRate != 0 || got.AutoResolveRate != 0 {
		t.Fatalf("rates = %+v", got)
	}
	if len(got.TopFingerprints) != 0 || len(got.UserStats) != 0 || len(got.TopAlerts) != 0 {
		t.Fatalf("lists = %+v", got)
	}
	if len(got.Hourly) != 24 {
		t.Fatalf("hourly = %d, want 24", len(got.Hourly))
	}
	if got.TrendGrain != "day" {
		t.Fatalf("trend_grain = %s, want day", got.TrendGrain)
	}
	if len(got.Trend) == 0 || len(got.PrevTrend) != len(got.Trend) {
		t.Fatalf("trend = %d prev = %d", len(got.Trend), len(got.PrevTrend))
	}
	for _, bucket := range got.Trend {
		if bucket.AlertCount != 0 || bucket.HumanIncidentCount != 0 {
			t.Fatalf("empty trend bucket = %+v", bucket)
		}
	}
	if len(got.AlertDeltas) != 0 {
		t.Fatalf("alert_deltas = %+v", got.AlertDeltas)
	}
}

func TestOverviewCountsNoiseMTTAMTTRAndRates(t *testing.T) {
	h := newStatsHarness(t)
	from := h.now.Add(-2 * time.Hour)
	to := h.now.Add(time.Hour)

	h.insertAlert("fp-a", h.now.Add(-90*time.Minute))
	h.insertAlert("fp-a", h.now.Add(-80*time.Minute))
	h.insertAlert("fp-b", h.now.Add(-70*time.Minute))
	h.insertAlert("fp-old", h.now.Add(-10*24*time.Hour))

	acked := h.insertIncident("fp-a", h.now.Add(-90*time.Minute), incidentTimes{
		ackedAt:    ptrTime(h.now.Add(-90*time.Minute + 30*time.Second)),
		resolvedAt: ptrTime(h.now.Add(-90*time.Minute + 90*time.Second)),
		reason:     "manual",
		status:     "Resolved",
		assignee:   h.memberID,
	})
	h.insertAckEvent(acked, h.memberID, h.now.Add(-90*time.Minute+30*time.Second))

	auto := h.insertIncident("fp-b", h.now.Add(-70*time.Minute), incidentTimes{
		resolvedAt: ptrTime(h.now.Add(-70*time.Minute + 120*time.Second)),
		reason:     "auto_resolved",
		status:     "Resolved",
	})
	_ = auto

	open := h.insertIncident("fp-c", h.now.Add(-60*time.Minute), incidentTimes{
		status: "Triggered",
	})
	h.insertNotified(open, "escalate")

	h.insertIncident("fp-old", h.now.Add(-10*24*time.Hour), incidentTimes{status: "Triggered"})

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.AlertCount != 3 {
		t.Fatalf("alert_count = %d, want 3", got.AlertCount)
	}
	if got.IncidentCount != 3 {
		t.Fatalf("incident_count = %d, want 3", got.IncidentCount)
	}
	if got.NoiseReduction != NoiseReduction(3, 3) {
		t.Fatalf("noise_reduction = %v", got.NoiseReduction)
	}
	if got.MTTASeconds != 30 {
		t.Fatalf("mtta_seconds = %v, want 30", got.MTTASeconds)
	}
	if got.HumanMTTASeconds != 30 {
		t.Fatalf("human_mtta_seconds = %v, want 30", got.HumanMTTASeconds)
	}
	if got.MTTRSeconds != 105 {
		t.Fatalf("mttr_seconds = %v, want 105", got.MTTRSeconds)
	}
	if got.AckRate != 1.0/3.0 {
		t.Fatalf("ack_rate = %v, want 1/3", got.AckRate)
	}
	if got.EscalateRate != 1.0/3.0 {
		t.Fatalf("escalate_rate = %v, want 1/3", got.EscalateRate)
	}
	if got.AutoResolveRate != 0.5 {
		t.Fatalf("auto_resolve_rate = %v, want 0.5", got.AutoResolveRate)
	}
}

func TestOverviewServiceFilterAndHalfOpenWindow(t *testing.T) {
	h := newStatsHarness(t)
	other := h.insertService("other")
	from := h.now.Add(-time.Hour)
	to := h.now

	h.insertAlertOn(h.serviceID, "fp-in", from)
	h.insertAlertOn(h.serviceID, "fp-to", to)
	h.insertAlertOn(other, "fp-other", from.Add(time.Minute))
	h.insertIncidentOn(h.serviceID, "fp-in", from, incidentTimes{status: "Triggered"})
	h.insertIncidentOn(h.serviceID, "fp-to", to, incidentTimes{status: "Triggered"})
	h.insertIncidentOn(other, "fp-other", from.Add(time.Minute), incidentTimes{status: "Triggered"})

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to), ServiceID: h.serviceID})
	if err != nil {
		t.Fatal(err)
	}
	if got.AlertCount != 1 || got.IncidentCount != 1 {
		t.Fatalf("filtered counts alerts=%d incidents=%d, want 1 and 1", got.AlertCount, got.IncidentCount)
	}
}

func TestOverviewTopFingerprintsLimitTen(t *testing.T) {
	h := newStatsHarness(t)
	from := h.now.Add(-time.Hour)
	to := h.now.Add(time.Hour)
	for i := 0; i < 12; i++ {
		fp := "fp-" + string(rune('a'+i))
		for n := 0; n <= i; n++ {
			h.insertAlert(fp, h.now.Add(-time.Duration(n)*time.Minute))
		}
	}
	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TopFingerprints) != 10 {
		t.Fatalf("top_fingerprints = %d, want 10", len(got.TopFingerprints))
	}
	if got.TopFingerprints[0].Count < got.TopFingerprints[9].Count {
		t.Fatalf("top fingerprints not sorted by count: %+v", got.TopFingerprints)
	}
	if got.TopFingerprints[0].Fingerprint != "fp-l" || got.TopFingerprints[0].Count != 12 {
		t.Fatalf("top = %+v, want fp-l count 12", got.TopFingerprints[0])
	}
}

func TestOverviewGovernanceMetrics(t *testing.T) {
	h := newStatsHarness(t)
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	localNow := h.now.In(loc)
	night := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 3, 0, 0, 0, loc)
	if !night.Before(h.now) {
		night = night.Add(-24 * time.Hour)
	}
	from := night.Add(-2 * time.Hour)
	to := night.Add(3 * time.Hour)

	for i := 0; i < 9; i++ {
		created := night.Add(time.Duration(i) * time.Minute)
		resolved := created.Add(20 * time.Second)
		h.insertAlert("Redis Connection Timeout", created)
		h.insertIncident("Redis Connection Timeout", created, incidentTimes{
			resolvedAt: &resolved,
			reason:     "auto_resolved",
			status:     "Resolved",
		})
	}
	created := night.Add(30 * time.Minute)
	ackedAt := created.Add(18 * time.Second)
	resolvedAt := created.Add(6 * time.Minute)
	human := h.insertIncident("Checkout API 5xx", created, incidentTimes{
		ackedAt:    &ackedAt,
		resolvedAt: &resolvedAt,
		reason:     "manual",
		status:     "Resolved",
		assignee:   h.memberID,
	})
	h.insertAckEvent(human, h.memberID, ackedAt)
	h.insertNotified(human, "escalate")
	h.insertAlert("Checkout API 5xx", night.Add(30*time.Minute))

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.NoiseRatio != 0.9 {
		t.Fatalf("noise_ratio = %v, want 0.9", got.NoiseRatio)
	}
	if got.OffHoursPages != 10 {
		t.Fatalf("off_hours_pages = %d, want 10", got.OffHoursPages)
	}
	if got.HumanMTTRSeconds != 360 {
		t.Fatalf("human_mttr_seconds = %v, want 360", got.HumanMTTRSeconds)
	}
	if got.EscalateRate != 0.1 {
		t.Fatalf("escalate_rate = %v, want 0.1", got.EscalateRate)
	}
	if len(got.TopAlerts) == 0 || got.TopAlerts[0].Title != "Redis Connection Timeout" {
		t.Fatalf("top_alerts = %+v", got.TopAlerts)
	}
	if !got.TopAlerts[0].Flapping {
		t.Fatalf("expected flapping on %+v", got.TopAlerts[0])
	}
	if got.Hourly[3].Count == 0 {
		t.Fatalf("hourly[3] = %+v", got.Hourly)
	}
}

func TestOverviewTrendDeltasAndUserLoad(t *testing.T) {
	h := newStatsHarness(t)
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	to := time.Date(2026, 12, 30, 18, 0, 0, 0, loc)
	from := to.Add(-72 * time.Hour)
	prevFrom := from.Add(-72 * time.Hour)

	for i := 0; i < 2; i++ {
		h.insertAlert("Redis Connection Timeout", prevFrom.Add(time.Duration(i+1)*time.Hour))
	}
	for i := 0; i < 5; i++ {
		h.insertAlert("Checkout API 5xx", prevFrom.Add(time.Duration(i+1)*time.Hour))
	}
	for i := 0; i < 5; i++ {
		h.insertAlert("Redis Connection Timeout", from.Add(time.Duration(i+1)*time.Hour))
	}
	h.insertAlert("Checkout API 5xx", from.Add(2*time.Hour))

	night := time.Date(2026, 12, 29, 3, 0, 0, 0, loc)
	ackedAt := night.Add(20 * time.Second)
	resolvedAt := night.Add(4 * time.Minute)
	human := h.insertIncident("Redis Connection Timeout", night, incidentTimes{
		ackedAt:    &ackedAt,
		resolvedAt: &resolvedAt,
		reason:     "manual",
		status:     "Resolved",
		assignee:   h.memberID,
	})
	h.insertAckEvent(human, h.memberID, ackedAt)
	h.insertResolveEvent(human, h.memberID, resolvedAt)

	autoResolved := night.Add(30 * time.Minute)
	autoDone := autoResolved.Add(15 * time.Second)
	h.insertIncident("Checkout API 5xx", autoResolved, incidentTimes{
		resolvedAt: &autoDone,
		reason:     "auto_resolved",
		status:     "Resolved",
	})

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.TrendGrain != "day" {
		t.Fatalf("trend_grain = %s, want day", got.TrendGrain)
	}
	var alertSum, humanSum, prevSum int64
	for _, bucket := range got.Trend {
		alertSum += bucket.AlertCount
		humanSum += bucket.HumanIncidentCount
	}
	for _, bucket := range got.PrevTrend {
		prevSum += bucket.AlertCount
	}
	if alertSum != 6 {
		t.Fatalf("trend alerts = %d, want 6", alertSum)
	}
	if humanSum != 1 {
		t.Fatalf("trend human incidents = %d, want 1", humanSum)
	}
	if prevSum != 7 {
		t.Fatalf("prev trend alerts = %d, want 7", prevSum)
	}
	if len(got.AlertDeltas) < 2 {
		t.Fatalf("alert_deltas = %+v", got.AlertDeltas)
	}
	if got.AlertDeltas[0].Title != "Checkout API 5xx" || got.AlertDeltas[0].Delta != -4 {
		t.Fatalf("top delta = %+v, want Checkout -4", got.AlertDeltas[0])
	}
	if got.AlertDeltas[1].Title != "Redis Connection Timeout" || got.AlertDeltas[1].Delta != 3 {
		t.Fatalf("second delta = %+v, want Redis +3", got.AlertDeltas[1])
	}
	if len(got.UserStats) != 1 {
		t.Fatalf("user_stats = %+v", got.UserStats)
	}
	row := got.UserStats[0]
	if row.DisplayName != "Member" || row.AckCount != 1 || row.ResolveCount != 1 || row.OffHoursAckCount != 1 {
		t.Fatalf("user load = %+v", row)
	}
}

func TestOverviewUserStatsUsesAckActor(t *testing.T) {
	h := newStatsHarness(t)
	from := h.now.Add(-time.Hour)
	to := h.now.Add(time.Hour)
	created := h.now.Add(-30 * time.Minute)
	ackedAt := created.Add(10 * time.Second)
	resolvedAt := ackedAt.Add(40 * time.Second)

	id := h.insertIncident("fp-user", created, incidentTimes{
		ackedAt:    &ackedAt,
		resolvedAt: &resolvedAt,
		reason:     "manual",
		status:     "Resolved",
		assignee:   h.adminID, // reassigned after ack; stats must follow ack actor
	})
	h.insertAckEvent(id, h.memberID, ackedAt)

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.UserStats) != 1 {
		t.Fatalf("user_stats = %+v, want 1 row for ack actor", got.UserStats)
	}
	row := got.UserStats[0]
	if row.UserID != formatUUID(h.memberID) {
		t.Fatalf("user_id = %s, want ack actor %s", row.UserID, formatUUID(h.memberID))
	}
	if row.AckCount != 1 {
		t.Fatalf("ack_count = %d, want 1", row.AckCount)
	}
	if row.AvgHandleSeconds != 40 {
		t.Fatalf("avg_handle_seconds = %v, want 40", row.AvgHandleSeconds)
	}
}

func TestOverviewEscalateJobCountsWithoutNotifyEvent(t *testing.T) {
	h := newStatsHarness(t)
	from := h.now.Add(-time.Hour)
	to := h.now.Add(time.Hour)
	id := h.insertIncident("fp-job", h.now.Add(-10*time.Minute), incidentTimes{status: "Triggered"})
	h.insertEscalateJob(id)

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.EscalateRate != 0 {
		t.Fatalf("escalate_rate = %v, want 0 when only a pending escalate job exists", got.EscalateRate)
	}
}

func TestOverviewOneStepAckEscalateCountsAsEscalation(t *testing.T) {
	h := newStatsHarness(t)
	h.insertOneStepPolicy()
	from := h.now.Add(-time.Hour)
	to := h.now.Add(time.Hour)
	id := h.insertIncident("fp-ack-esc", h.now.Add(-10*time.Minute), incidentTimes{
		ackedAt:  ptrTime(h.now.Add(-9 * time.Minute)),
		status:   "Acknowledged",
		assignee: h.memberID,
	})
	h.insertAckEvent(id, h.memberID, h.now.Add(-9*time.Minute))
	// One-step policy: last step is 1. Engine writes ack_timeout at step 0,
	// then ack_escalate at the last step. Neither reason=escalate nor step>1.
	h.insertNotifiedAt(id, "triggered", 1)
	h.insertNotifiedAt(id, "ack_timeout", 0)
	h.insertNotifiedAt(id, "ack_escalate", 1)

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.EscalateRate != 1 {
		t.Fatalf("escalate_rate = %v, want 1 when one-step policy already notified ack_escalate", got.EscalateRate)
	}
}

func TestOverviewAckTimeoutAndSnoozeExpiredDoNotCountAsEscalation(t *testing.T) {
	h := newStatsHarness(t)
	from := h.now.Add(-time.Hour)
	to := h.now.Add(time.Hour)
	timeoutID := h.insertIncident("fp-ack-timeout", h.now.Add(-20*time.Minute), incidentTimes{
		ackedAt:  ptrTime(h.now.Add(-19 * time.Minute)),
		status:   "Acknowledged",
		assignee: h.memberID,
	})
	h.insertNotifiedAt(timeoutID, "triggered", 1)
	h.insertNotifiedAt(timeoutID, "ack_timeout", 0)

	snoozeID := h.insertIncident("fp-snooze", h.now.Add(-15*time.Minute), incidentTimes{status: "Triggered"})
	h.insertNotifiedAt(snoozeID, "triggered", 1)
	h.insertNotifiedAt(snoozeID, "snooze_expired", 0)

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.EscalateRate != 0 {
		t.Fatalf("escalate_rate = %v, want 0 when only ack_timeout or snooze_expired notified", got.EscalateRate)
	}
}

func TestOverviewMTTAUsesFirstAckAfterUnack(t *testing.T) {
	h := newStatsHarness(t)
	from := h.now.Add(-time.Hour)
	to := h.now.Add(time.Hour)
	created := h.now.Add(-30 * time.Minute)
	firstAck := created.Add(30 * time.Second)
	secondAck := created.Add(120 * time.Second)

	id := h.insertIncident("fp-reack", created, incidentTimes{
		ackedAt:  &secondAck,
		status:   "Acknowledged",
		assignee: h.memberID,
	})
	h.insertAckEvent(id, h.memberID, firstAck)
	h.insertUnackEvent(id, h.memberID, firstAck.Add(10*time.Second))
	h.insertAckEvent(id, h.memberID, secondAck)

	got, err := Overview(context.Background(), h.db, Query{From: ts(from), To: ts(to)})
	if err != nil {
		t.Fatal(err)
	}
	if got.MTTASeconds != 30 {
		t.Fatalf("mtta_seconds = %v, want 30 from first ack", got.MTTASeconds)
	}
}

func TestOverviewQueryFailure(t *testing.T) {
	h := newStatsHarness(t)
	h.db.Close()
	_, err := Overview(context.Background(), h.db, Query{
		From: ts(h.now.Add(-time.Hour)),
		To:   ts(h.now),
	})
	if err == nil {
		t.Fatal("expected query error")
	}
}

type statsHarness struct {
	t             *testing.T
	db            *store.DB
	queries       *sqlc.Queries
	now           time.Time
	serviceID     pgtype.UUID
	adminID       pgtype.UUID
	memberID      pgtype.UUID
	integrationID pgtype.UUID
	alertSeq      int
}

type incidentTimes struct {
	ackedAt    *time.Time
	resolvedAt *time.Time
	reason     string
	status     string
	assignee   pgtype.UUID
}

func newStatsHarness(t *testing.T) *statsHarness {
	t.Helper()
	dsn := os.Getenv(testDSNEnv)
	if dsn == "" {
		t.Fatal("EASYONCALL_DATABASE_URL not set")
	}
	lockSharedTestDB(t, dsn)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	ctx := context.Background()
	if _, err := db.Exec(ctx, `
		truncate table
			api_tokens,
			status_page_monitors, status_pages, probe_test_requests, heartbeats,
			monitor_states, monitor_probe_states, monitor_results, monitor_probes,
			probe_credentials, monitors, probes,
			weekly_reports, kb_articles, inhibition_rules,
			notification_deliveries, jobs, silences, incident_events, incident_alerts,
			incidents, alerts, schedule_overrides, schedules, notification_channels,
			integrations, services, escalation_steps, escalation_policies,
			team_members, teams, sessions, users,
			oidc_login_states, user_oidc_identities
		restart identity cascade`); err != nil {
		t.Fatal(err)
	}

	hash, err := auth.HashPassword("pass")
	if err != nil {
		t.Fatal(err)
	}
	q := sqlc.New(db)
	admin, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Username: "admin", PasswordHash: hash, DisplayName: "Admin", Role: "admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	member, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Username: "member", PasswordHash: hash, DisplayName: "Member", Role: "member",
	})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := q.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name: "p", AckTimeoutSeconds: 1800, AckEscalateSeconds: 900, LoopLastLevel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := q.CreateService(ctx, sqlc.CreateServiceParams{
		Name: "svc", EscalationPolicyID: policy.ID, AggregateWindowSeconds: 300, IgnoreLabels: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var integrationID pgtype.UUID
	if err := db.QueryRow(ctx, `
		insert into integrations (name, type, key_hash, key_suffix, default_service_id, enabled)
		values ('hook', 'webhook', 'hash', 'sufx', $1, true)
		returning id
	`, svc.ID).Scan(&integrationID); err != nil {
		t.Fatal(err)
	}

	return &statsHarness{
		t:             t,
		db:            db,
		queries:       q,
		now:           time.Now().UTC().Truncate(time.Second),
		serviceID:     svc.ID,
		adminID:       admin.ID,
		memberID:      member.ID,
		integrationID: integrationID,
	}
}

func (h *statsHarness) insertService(name string) pgtype.UUID {
	h.t.Helper()
	var policyID pgtype.UUID
	if err := h.db.QueryRow(context.Background(), `select escalation_policy_id from services where id = $1`, h.serviceID).Scan(&policyID); err != nil {
		h.t.Fatal(err)
	}
	svc, err := h.queries.CreateService(context.Background(), sqlc.CreateServiceParams{
		Name: name, EscalationPolicyID: policyID, AggregateWindowSeconds: 300, IgnoreLabels: []string{},
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return svc.ID
}

func (h *statsHarness) insertAlert(fp string, at time.Time) {
	h.insertAlertOn(h.serviceID, fp, at)
}

func (h *statsHarness) insertAlertOn(serviceID pgtype.UUID, fp string, at time.Time) {
	h.t.Helper()
	h.alertSeq++
	_, err := h.db.Exec(context.Background(), `
		insert into alerts (integration_id, event_id, fingerprint, service_id, title, severity, status, starts_at, last_seen_at)
		values ($1, $2, $3, $4, $5, 'P2', 'firing', $6, $6)
	`, h.integrationID, fp+"-"+itoa(h.alertSeq), fp, serviceID, fp, at)
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *statsHarness) insertIncident(fp string, created time.Time, times incidentTimes) pgtype.UUID {
	return h.insertIncidentOn(h.serviceID, fp, created, times)
}

func (h *statsHarness) insertIncidentOn(serviceID pgtype.UUID, fp string, created time.Time, times incidentTimes) pgtype.UUID {
	h.t.Helper()
	if times.status == "" {
		times.status = "Triggered"
	}
	var id pgtype.UUID
	var acked, resolved any
	if times.ackedAt != nil {
		acked = *times.ackedAt
	}
	if times.resolvedAt != nil {
		resolved = *times.resolvedAt
	}
	var reason any
	if times.reason != "" {
		reason = times.reason
	}
	var assignee any
	if times.assignee.Valid {
		assignee = times.assignee
	}
	err := h.db.QueryRow(context.Background(), `
		insert into incidents (
			service_id, fingerprint, title, severity, status, assignee_id,
			acknowledged_at, resolved_at, resolve_reason, created_at, updated_at
		) values ($1,$2,$3,'P2',$4,$5,$6,$7,$8,$9,$9)
		returning id
	`, serviceID, fp, fp, times.status, assignee, acked, resolved, reason, created).Scan(&id)
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *statsHarness) insertAckEvent(incidentID, actor pgtype.UUID, at time.Time) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), `
		insert into incident_events (incident_id, actor_id, source, action, detail, created_at)
		values ($1, $2, 'ui', 'ack', '{}', $3)
	`, incidentID, actor, at)
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *statsHarness) insertResolveEvent(incidentID, actor pgtype.UUID, at time.Time) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), `
		insert into incident_events (incident_id, actor_id, source, action, detail, created_at)
		values ($1, $2, 'ui', 'resolve', '{}', $3)
	`, incidentID, actor, at)
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *statsHarness) insertUnackEvent(incidentID, actor pgtype.UUID, at time.Time) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), `
		insert into incident_events (incident_id, actor_id, source, action, detail, created_at)
		values ($1, $2, 'ui', 'unack', '{}', $3)
	`, incidentID, actor, at)
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *statsHarness) insertNotified(incidentID pgtype.UUID, reason string) {
	h.insertNotifiedAt(incidentID, reason, 2)
}

func (h *statsHarness) insertNotifiedAt(incidentID pgtype.UUID, reason string, step int) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), `
		insert into incident_events (incident_id, source, action, detail)
		values ($1, 'system', 'notified', jsonb_build_object('reason', $2::text, 'step', $3::int))
	`, incidentID, reason, step)
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *statsHarness) insertOneStepPolicy() {
	h.t.Helper()
	var policyID pgtype.UUID
	if err := h.db.QueryRow(context.Background(), `select escalation_policy_id from services where id = $1`, h.serviceID).Scan(&policyID); err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		insert into escalation_steps (policy_id, step_order, wait_seconds, target_type, target_id)
		values ($1, 1, 300, 'user', $2)
	`, policyID, h.memberID); err != nil {
		h.t.Fatal(err)
	}
}

func (h *statsHarness) insertEscalateJob(incidentID pgtype.UUID) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values ('escalate', jsonb_build_object('incident_id', $1::text), now(), $2)
	`, formatUUID(incidentID), "escalate:"+formatUUID(incidentID))
	if err != nil {
		h.t.Fatal(err)
	}
}

func lockSharedTestDB(t *testing.T, dsn string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, testDBLockKey); err != nil {
		_ = conn.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `select pg_advisory_unlock($1)`, testDBLockKey)
		_ = conn.Close(context.Background())
	})
}

func ptrTime(t time.Time) *time.Time { return &t }

func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

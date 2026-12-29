package alert

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const testDBLockKey = 87236401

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

const testDSNEnv = "EASYONCALL_DATABASE_URL"

type processorHarness struct {
	*Processor
	t             *testing.T
	db            *store.DB
	queries       *sqlc.Queries
	integrationID pgtype.UUID
	services      map[string]pgtype.UUID
	policyID      pgtype.UUID
	adminID       pgtype.UUID
	now           time.Time
}

func newProcessor(t *testing.T) *processorHarness {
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

	hash, err := auth.HashPassword("admin-pass")
	if err != nil {
		t.Fatal(err)
	}
	q := sqlc.New(db)
	admin, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Username:     "admin",
		PasswordHash: hash,
		DisplayName:  "Admin",
		Role:         "admin",
		WecomUserid:  pgtype.Text{},
		FeishuOpenID: pgtype.Text{},
		Phone:        pgtype.Text{},
	})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := q.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name:               "default",
		AckTimeoutSeconds:  1800,
		AckEscalateSeconds: 900,
		LoopLastLevel:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	integration, err := q.CreateIntegration(ctx, sqlc.CreateIntegrationParams{
		Name:      "hook",
		Type:      "webhook",
		KeyHash:   "hash",
		KeySuffix: "hash",
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	h := &processorHarness{
		Processor:     NewProcessor(db),
		t:             t,
		db:            db,
		queries:       q,
		integrationID: integration.ID,
		services:      map[string]pgtype.UUID{},
		policyID:      policy.ID,
		adminID:       admin.ID,
		now:           now,
	}
	h.Processor.now = func() time.Time { return h.now }
	return h
}

func (p *processorHarness) serviceID(name string) pgtype.UUID {
	p.t.Helper()
	if id, ok := p.services[name]; ok {
		return id
	}
	svc, err := p.queries.CreateService(context.Background(), sqlc.CreateServiceParams{
		Name:                   name,
		EscalationPolicyID:     p.policyID,
		AggregateWindowSeconds: 300,
		IgnoreLabels:           []string{},
	})
	if err != nil {
		p.t.Fatal(err)
	}
	p.services[name] = svc.ID
	return svc.ID
}

func (p *processorHarness) insertAlert(service, fingerprint, alertName, status string) string {
	p.t.Helper()
	return p.insertAlertAt(service, fingerprint, alertName, status, p.now)
}

func (p *processorHarness) insertAlertWithLabels(service, fingerprint, alertName, status string, extra map[string]string) string {
	p.t.Helper()
	labels := map[string]string{"alertname": alertName}
	for key, value := range extra {
		labels[key] = value
	}
	return p.insertAlertLabelsAt(service, fingerprint, alertName, status, labels, p.now)
}

func (p *processorHarness) insertAlertAt(service, fingerprint, alertName, status string, at time.Time) string {
	p.t.Helper()
	return p.insertAlertLabelsAt(service, fingerprint, alertName, status, map[string]string{"alertname": alertName}, at)
}

func (p *processorHarness) insertAlertLabelsAt(service, fingerprint, alertName, status string, labels map[string]string, at time.Time) string {
	p.t.Helper()
	raw, err := json.Marshal(labels)
	if err != nil {
		p.t.Fatal(err)
	}
	alert, err := p.queries.CreateAlert(context.Background(), sqlc.CreateAlertParams{
		IntegrationID: p.integrationID,
		Fingerprint:   fingerprint,
		ServiceID:     p.serviceID(service),
		Title:         alertName,
		Severity:      "P2",
		Status:        status,
		Labels:        raw,
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: at, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: at, Valid: true},
	})
	if err != nil {
		p.t.Fatal(err)
	}
	return formatUUID(alert.ID)
}

func (p *processorHarness) process(alertID string) string {
	p.t.Helper()
	id, err := p.Process(context.Background(), alertID)
	if err != nil {
		p.t.Fatal(err)
	}
	return id
}

func (p *processorHarness) incident(id string) sqlc.Incident {
	p.t.Helper()
	var inc sqlc.Incident
	err := p.db.QueryRow(context.Background(), `
		select id, service_id, fingerprint, alert_name, title, severity, status,
		       assignee_id, acknowledged_at, resolved_at, snoozed_until, monitor_recovered,
		       resolve_reason, occurrence_count, version, created_at, updated_at
		from incidents where id = $1`, id).Scan(
		&inc.ID, &inc.ServiceID, &inc.Fingerprint, &inc.AlertName, &inc.Title, &inc.Severity, &inc.Status,
		&inc.AssigneeID, &inc.AcknowledgedAt, &inc.ResolvedAt, &inc.SnoozedUntil, &inc.MonitorRecovered,
		&inc.ResolveReason, &inc.OccurrenceCount, &inc.Version, &inc.CreatedAt, &inc.UpdatedAt,
	)
	if err != nil {
		p.t.Fatal(err)
	}
	return inc
}

func (p *processorHarness) incidentCount() int {
	p.t.Helper()
	var n int
	if err := p.db.QueryRow(context.Background(), `select count(*) from incidents`).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

func (p *processorHarness) notifyCount() int {
	p.t.Helper()
	var n int
	if err := p.db.QueryRow(context.Background(), `select count(*) from notification_deliveries`).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

func (p *processorHarness) alertStatus(id string) string {
	p.t.Helper()
	var status string
	if err := p.db.QueryRow(context.Background(), `select status from alerts where id = $1`, id).Scan(&status); err != nil {
		p.t.Fatal(err)
	}
	return status
}

func (p *processorHarness) insertSilence(service string, matchers map[string]string, start, end time.Time) {
	p.t.Helper()
	raw, err := json.Marshal(matchers)
	if err != nil {
		p.t.Fatal(err)
	}
	var serviceID any
	if service != "" {
		serviceID = p.serviceID(service)
	}
	if _, err := p.db.Exec(context.Background(), `
		insert into silences (service_id, matchers, starts_at, ends_at, created_by, comment)
		values ($1, $2, $3, $4, $5, 'test')`,
		serviceID, raw, start, end, p.adminID); err != nil {
		p.t.Fatal(err)
	}
}

func TestDedupDoesNotOpenSecondIncident(t *testing.T) {
	p := newProcessor(t)
	a1 := p.insertAlert("checkout", "fp-1", "HighError", "firing")
	id1, err := p.Process(context.Background(), a1)
	if err != nil {
		t.Fatal(err)
	}
	a2 := p.insertAlert("checkout", "fp-1", "HighError", "firing")
	id2, err := p.Process(context.Background(), a2)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("%s != %s", id1, id2)
	}
}

func TestDedupIncrementsOccurrenceCount(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	inc := p.incident(id)
	if inc.OccurrenceCount != 2 {
		t.Fatalf("occurrence_count = %d, want 2", inc.OccurrenceCount)
	}
	if p.incidentCount() != 1 {
		t.Fatalf("incident count = %d, want 1", p.incidentCount())
	}
}

func TestSilenceCreatesSuppressedIncidentWithoutNotify(t *testing.T) {
	p := newProcessor(t)
	p.insertSilence("checkout", map[string]string{"alertname": "HighError"}, p.now.Add(-time.Hour), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	inc := p.incident(id)
	if inc.Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed", inc.Status)
	}
	if p.notifyCount() != 0 {
		t.Fatalf("silenced incident must not notify, got %d deliveries", p.notifyCount())
	}
}

func TestSilencePrecedesDedup(t *testing.T) {
	p := newProcessor(t)
	openID := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	p.insertSilence("checkout", map[string]string{}, p.now.Add(-time.Minute), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if id != openID {
		t.Fatalf("silence should attach to open incident, got %s want %s", id, openID)
	}
	if p.incident(id).Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed", p.incident(id).Status)
	}
}

func TestExpiredSilenceDoesNotSuppress(t *testing.T) {
	p := newProcessor(t)
	p.insertSilence("checkout", map[string]string{}, p.now.Add(-2*time.Hour), p.now.Add(-time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if p.incident(id).Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", p.incident(id).Status)
	}
}

func TestAggregateSameAlertNameWithinDefaultWindow(t *testing.T) {
	p := newProcessor(t)
	id1 := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	p.now = p.now.Add(4 * time.Minute)
	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id1 != id2 {
		t.Fatalf("expected aggregation within 5m, %s != %s", id1, id2)
	}
}

func TestAggregateOpensNewIncidentAfterWindow(t *testing.T) {
	p := newProcessor(t)
	id1 := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	p.now = p.now.Add(5*time.Minute + time.Second)
	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id1 == id2 {
		t.Fatal("expected new incident after default 5m window")
	}
}

func TestAggregateUsesFingerprintWhenAlertNameMissing(t *testing.T) {
	p := newProcessor(t)
	id1 := p.process(p.insertAlert("checkout", "fp-same", "", "firing"))
	id2 := p.process(p.insertAlert("checkout", "fp-same", "", "firing"))
	if id1 != id2 {
		t.Fatalf("%s != %s", id1, id2)
	}
	id3 := p.process(p.insertAlert("checkout", "fp-other", "", "firing"))
	if id3 == id1 {
		t.Fatal("different fingerprint without alertname must not aggregate")
	}
}

func TestStormMergesAfterMoreThanTwentyNewIncidents(t *testing.T) {
	p := newProcessor(t)
	seen := map[string]struct{}{}
	for i := 0; i < 21; i++ {
		fp := "fp-" + string(rune('a'+i))
		name := "Alert-" + string(rune('a'+i))
		id := p.process(p.insertAlert("checkout", fp, name, "firing"))
		if p.incident(id).Title == "告警风暴" {
			t.Fatalf("incident %d should not be storm yet", i+1)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != 21 {
		t.Fatalf("got %d incidents, want 21", len(seen))
	}
	stormID := p.process(p.insertAlert("checkout", "fp-storm", "Alert-storm", "firing"))
	storm := p.incident(stormID)
	if storm.Title != "告警风暴" {
		t.Fatalf("title = %q, want 告警风暴", storm.Title)
	}
	again := p.process(p.insertAlert("checkout", "fp-storm-2", "Alert-storm-2", "firing"))
	if again != stormID {
		t.Fatalf("subsequent storm alert %s != %s", again, stormID)
	}
}

func TestStormWindowIsOneMinute(t *testing.T) {
	p := newProcessor(t)
	for i := 0; i < 21; i++ {
		fp := "fp-" + string(rune('a'+i))
		name := "Alert-" + string(rune('a'+i))
		p.process(p.insertAlert("checkout", fp, name, "firing"))
	}
	p.now = p.now.Add(time.Minute + time.Second)
	id := p.process(p.insertAlert("checkout", "fp-later", "Alert-later", "firing"))
	if p.incident(id).Title == "告警风暴" {
		t.Fatal("storm window should expire after 1 minute")
	}
}

func TestResolvedAutoResolvesTriggeredIncident(t *testing.T) {
	p := newProcessor(t)
	firingID := p.insertAlert("checkout", "fp-1", "HighError", "firing")
	id := p.process(firingID)
	p.process(p.insertAlert("checkout", "fp-1", "HighError", "resolved"))
	if p.alertStatus(firingID) != "resolved" {
		t.Fatalf("alert status = %s, want resolved", p.alertStatus(firingID))
	}
	inc := p.incident(id)
	if inc.Status != "Resolved" {
		t.Fatalf("status = %s, want Resolved", inc.Status)
	}
	if !inc.ResolveReason.Valid || inc.ResolveReason.String != "auto_resolved" {
		t.Fatalf("resolve_reason = %+v, want auto_resolved", inc.ResolveReason)
	}
}

func TestResolvedKeepsAcknowledgedUntilManualClose(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if _, err := p.db.Exec(context.Background(), `update incidents set status = 'Acknowledged' where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	p.process(p.insertAlert("checkout", "fp-1", "HighError", "resolved"))
	inc := p.incident(id)
	if inc.Status != "Acknowledged" {
		t.Fatalf("status = %s, want Acknowledged", inc.Status)
	}
	if !inc.MonitorRecovered {
		t.Fatal("expected monitor_recovered=true")
	}
}

func TestResolvedKeepsSnoozedUntilManualClose(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if _, err := p.db.Exec(context.Background(), `update incidents set status = 'Snoozed' where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	p.process(p.insertAlert("checkout", "fp-1", "HighError", "resolved"))
	inc := p.incident(id)
	if inc.Status != "Snoozed" {
		t.Fatalf("status = %s, want Snoozed", inc.Status)
	}
	if !inc.MonitorRecovered {
		t.Fatal("expected monitor_recovered=true")
	}
}

func TestPartialResolveDoesNotCloseIncident(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-a", "HighError", "resolved"))
	inc := p.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered while sibling alert still firing", inc.Status)
	}
}

func TestReopenWithinTwentyFourHours(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-1", "HighError", "resolved"))
	p.now = p.now.Add(23 * time.Hour)
	id2 := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("expected reopen %s, got %s", id, id2)
	}
	inc := p.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", inc.Status)
	}
}

func TestReopenAfterTwentyFourHoursCreatesNew(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-1", "HighError", "resolved"))
	p.now = p.now.Add(24*time.Hour + time.Second)
	id2 := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if id2 == id {
		t.Fatal("expected new incident after 24h")
	}
}

func TestProcessIsIdempotent(t *testing.T) {
	p := newProcessor(t)
	alertID := p.insertAlert("checkout", "fp-1", "HighError", "firing")
	id1 := p.process(alertID)
	id2 := p.process(alertID)
	if id1 != id2 {
		t.Fatalf("%s != %s", id1, id2)
	}
	if p.incidentCount() != 1 {
		t.Fatalf("incident count = %d, want 1", p.incidentCount())
	}
}

func TestExpiredSilenceLiftsExistingSuppressedIncident(t *testing.T) {
	p := newProcessor(t)
	p.insertSilence("checkout", map[string]string{"alertname": "HighError"}, p.now.Add(-time.Hour), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if p.incident(id).Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed", p.incident(id).Status)
	}

	p.now = p.now.Add(2 * time.Hour)
	id2 := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("expected existing incident %s, got %s", id, id2)
	}
	inc := p.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after silence expired", inc.Status)
	}
}

func TestConcurrentProcessSameAlertDoesNotDoubleCount(t *testing.T) {
	p := newProcessor(t)
	alertID := p.insertAlert("checkout", "fp-1", "HighError", "firing")

	const n = 8
	ids := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			ids[i], errs[i] = p.Process(context.Background(), alertID)
		}(i)
	}
	wg.Wait()

	var incidentID string
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("process %d: %v", i, errs[i])
		}
		if incidentID == "" {
			incidentID = ids[i]
		} else if ids[i] != incidentID {
			t.Fatalf("incident %s != %s", ids[i], incidentID)
		}
	}
	if p.incidentCount() != 1 {
		t.Fatalf("incident count = %d, want 1", p.incidentCount())
	}
	inc := p.incident(incidentID)
	if inc.OccurrenceCount != 1 {
		t.Fatalf("occurrence_count = %d, want 1", inc.OccurrenceCount)
	}
}

func TestReopenAggregatedSecondaryFingerprintWithinTwentyFourHours(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	idAgg := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if idAgg != id {
		t.Fatalf("expected aggregation %s, got %s", id, idAgg)
	}
	p.process(p.insertAlert("checkout", "fp-a", "HighError", "resolved"))
	p.process(p.insertAlert("checkout", "fp-b", "HighError", "resolved"))
	if p.incident(id).Status != "Resolved" {
		t.Fatalf("status = %s, want Resolved", p.incident(id).Status)
	}

	p.now = p.now.Add(23 * time.Hour)
	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("expected reopen of aggregated fingerprint incident %s, got %s", id, id2)
	}
	if p.incident(id).Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", p.incident(id).Status)
	}
}

func TestReopenAggregatedSecondaryFingerprintAfterTwentyFourHoursCreatesNew(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-a", "HighError", "resolved"))
	p.process(p.insertAlert("checkout", "fp-b", "HighError", "resolved"))

	p.now = p.now.Add(24*time.Hour + time.Second)
	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id2 == id {
		t.Fatal("expected new incident after 24h for aggregated secondary fingerprint")
	}
}

func TestOpenSecondaryFingerprintDedupAfterAggregateWindow(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	idAgg := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if idAgg != id {
		t.Fatalf("expected aggregation %s, got %s", id, idAgg)
	}

	p.now = p.now.Add(5*time.Minute + time.Second)
	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("open incident already containing fp-b must absorb later firing, got %s want %s", id2, id)
	}
	if p.incidentCount() != 1 {
		t.Fatalf("incident count = %d, want 1", p.incidentCount())
	}
}

func TestSilenceAttachesToOpenIncidentContainingSecondaryFingerprint(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	p.insertSilence("checkout", map[string]string{"fingerprint": "fp-b"}, p.now.Add(-time.Minute), p.now.Add(time.Hour))

	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("silence hit for contained fingerprint must attach to open incident, got %s want %s", id2, id)
	}
	if p.incidentCount() != 1 {
		t.Fatalf("incident count = %d, want 1", p.incidentCount())
	}
	if p.incident(id).Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered while sibling alert is still firing and unsilenced", p.incident(id).Status)
	}
}

func TestSilenceDoesNotSuppressAcknowledgedOrSnoozed(t *testing.T) {
	p := newProcessor(t)
	ackID := p.process(p.insertAlert("checkout", "fp-ack", "HighError", "firing"))
	if _, err := p.db.Exec(context.Background(), `update incidents set status = 'Acknowledged' where id = $1`, ackID); err != nil {
		t.Fatal(err)
	}
	p.insertSilence("checkout", map[string]string{"fingerprint": "fp-ack"}, p.now.Add(-time.Minute), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-ack", "HighError", "firing"))
	if id != ackID {
		t.Fatalf("silence hit must attach to acknowledged incident, got %s want %s", id, ackID)
	}
	if p.incident(ackID).Status != "Acknowledged" {
		t.Fatalf("acknowledged status = %s, want Acknowledged", p.incident(ackID).Status)
	}

	snoozeID := p.process(p.insertAlert("payments", "fp-snooze", "DiskFull", "firing"))
	if _, err := p.db.Exec(context.Background(), `update incidents set status = 'Snoozed' where id = $1`, snoozeID); err != nil {
		t.Fatal(err)
	}
	p.insertSilence("payments", map[string]string{"fingerprint": "fp-snooze"}, p.now.Add(-time.Minute), p.now.Add(time.Hour))
	id = p.process(p.insertAlert("payments", "fp-snooze", "DiskFull", "firing"))
	if id != snoozeID {
		t.Fatalf("silence hit must attach to snoozed incident, got %s want %s", id, snoozeID)
	}
	if p.incident(snoozeID).Status != "Snoozed" {
		t.Fatalf("snoozed status = %s, want Snoozed", p.incident(snoozeID).Status)
	}
}

func TestPartialSilenceDoesNotSuppressIncidentWithUnsilencedFiringAlerts(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	p.insertSilence("checkout", map[string]string{"fingerprint": "fp-b"}, p.now.Add(-time.Minute), p.now.Add(time.Hour))

	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("partial silence must attach to open incident, got %s want %s", id2, id)
	}
	if p.incident(id).Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered while fp-a is still firing and unsilenced", p.incident(id).Status)
	}
}

func TestAttachDoesNotLiftSuppressionWhileOtherFiringAlertsRemainSilenced(t *testing.T) {
	p := newProcessor(t)
	p.insertSilence("checkout", map[string]string{"fingerprint": "fp-a"}, p.now.Add(-time.Hour), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-a", "HighError", "firing"))
	if p.incident(id).Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed", p.incident(id).Status)
	}

	id2 := p.process(p.insertAlert("checkout", "fp-b", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("unsilenced sibling must attach to suppressed incident, got %s want %s", id2, id)
	}
	if p.incident(id).Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed while fp-a is still firing and silenced", p.incident(id).Status)
	}
}

func TestReopenClearsAssignee(t *testing.T) {
	p := newProcessor(t)
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if _, err := p.db.Exec(context.Background(), `
		update incidents
		set status = 'Resolved',
		    assignee_id = $2,
		    acknowledged_at = now(),
		    resolved_at = now(),
		    resolve_reason = 'manual'
		where id = $1`, id, p.adminID); err != nil {
		t.Fatal(err)
	}
	p.now = p.now.Add(time.Hour)
	id2 := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if id2 != id {
		t.Fatalf("expected reopen %s, got %s", id, id2)
	}
	inc := p.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", inc.Status)
	}
	if inc.AssigneeID.Valid {
		t.Fatalf("reopen must clear assignee_id, got %v", inc.AssigneeID)
	}
	if inc.AcknowledgedAt.Valid {
		t.Fatalf("reopen must clear acknowledged_at, got %v", inc.AcknowledgedAt)
	}
}

func TestStormFingerprintDedup(t *testing.T) {
	p := newProcessor(t)
	for i := 0; i < 21; i++ {
		fp := "fp-" + string(rune('a'+i))
		name := "Alert-" + string(rune('a'+i))
		p.process(p.insertAlert("checkout", fp, name, "firing"))
	}
	stormID := p.process(p.insertAlert("checkout", "fp-storm", "Alert-storm", "firing"))
	if p.incident(stormID).Title != "告警风暴" {
		t.Fatalf("title = %q, want 告警风暴", p.incident(stormID).Title)
	}

	p.now = p.now.Add(5*time.Minute + time.Second)
	id2 := p.process(p.insertAlert("checkout", "fp-storm", "Alert-storm", "firing"))
	if id2 != stormID {
		t.Fatalf("open storm incident containing fp-storm must absorb later firing, got %s want %s", id2, stormID)
	}
	if p.incidentCount() != 22 {
		t.Fatalf("incident count = %d, want 22", p.incidentCount())
	}
}

func TestLiftExpiredSuppressionsWithoutNewFiring(t *testing.T) {
	p := newProcessor(t)
	p.insertSilence("checkout", map[string]string{"alertname": "HighError"}, p.now.Add(-time.Hour), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if p.incident(id).Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed", p.incident(id).Status)
	}

	p.now = p.now.Add(2 * time.Hour)
	if err := p.LiftExpiredSuppressions(context.Background()); err != nil {
		t.Fatal(err)
	}
	inc := p.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after silence ended without a new firing", inc.Status)
	}
}

func TestInhibitionSuppressesTargetAndLiftsWhenSourceResolves(t *testing.T) {
	p := newProcessor(t)
	sourceRaw, err := json.Marshal(map[string]string{"alertname": "NodeDown"})
	if err != nil {
		t.Fatal(err)
	}
	targetRaw, err := json.Marshal(map[string]string{"alertname": "PodCrash"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.queries.CreateInhibitionRule(context.Background(), sqlc.CreateInhibitionRuleParams{
		Name:           "node-covers-pod",
		SourceMatchers: sourceRaw,
		TargetMatchers: targetRaw,
		EqualLabels:    []string{"node"},
		Enabled:        true,
	}); err != nil {
		t.Fatal(err)
	}

	sourceID := p.process(p.insertAlertWithLabels("checkout", "fp-node", "NodeDown", "firing", map[string]string{"node": "a"}))
	targetID := p.process(p.insertAlertWithLabels("checkout", "fp-pod", "PodCrash", "firing", map[string]string{"node": "a"}))
	if p.incident(sourceID).Status != "Triggered" {
		t.Fatalf("source status = %s, want Triggered", p.incident(sourceID).Status)
	}
	if p.incident(targetID).Status != "Suppressed" {
		t.Fatalf("target status = %s, want Suppressed", p.incident(targetID).Status)
	}

	// 换服务，避免同 alertname 被聚合进已经抑制的 PodCrash 故障。
	otherID := p.process(p.insertAlertWithLabels("payments", "fp-other", "PodCrash", "firing", map[string]string{"node": "b"}))
	if p.incident(otherID).Status != "Triggered" {
		t.Fatalf("other node status = %s, want Triggered", p.incident(otherID).Status)
	}

	p.process(p.insertAlertWithLabels("checkout", "fp-node", "NodeDown", "resolved", map[string]string{"node": "a"}))
	if p.incident(sourceID).Status != "Resolved" {
		t.Fatalf("source status = %s, want Resolved", p.incident(sourceID).Status)
	}
	if p.incident(targetID).Status != "Triggered" {
		t.Fatalf("target status = %s, want Triggered after source resolved", p.incident(targetID).Status)
	}
}

func TestLiftExpiredSuppressionsKeepsActiveSilence(t *testing.T) {
	p := newProcessor(t)
	p.insertSilence("checkout", map[string]string{"alertname": "HighError"}, p.now.Add(-time.Hour), p.now.Add(time.Hour))
	id := p.process(p.insertAlert("checkout", "fp-1", "HighError", "firing"))
	if err := p.LiftExpiredSuppressions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.incident(id).Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed while silence is still active", p.incident(id).Status)
	}
}

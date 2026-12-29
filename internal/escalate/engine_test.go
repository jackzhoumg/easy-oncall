package escalate

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/jobs"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const testDBLockKey = 87236401
const testDSNEnv = "EASYONCALL_DATABASE_URL"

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

type engineHarness struct {
	*Engine
	t             *testing.T
	db            *store.DB
	queries       *sqlc.Queries
	queue         *jobs.Queue
	policyID      pgtype.UUID
	serviceID     pgtype.UUID
	adminID       pgtype.UUID
	userA         pgtype.UUID
	userB         pgtype.UUID
	userC         pgtype.UUID
	integrationID pgtype.UUID
	now           time.Time
}

func newEngine(t *testing.T) *engineHarness {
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

	q := sqlc.New(db)
	admin := mustUser(t, q, "admin", "admin")
	userA := mustUser(t, q, "alice", "member")
	userB := mustUser(t, q, "bob", "member")
	userC := mustUser(t, q, "carol", "member")

	policy, err := q.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name:               "default",
		AckTimeoutSeconds:  1800,
		AckEscalateSeconds: 900,
		LoopLastLevel:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	mustStep(t, q, policy.ID, 1, 300, "user", userA.ID)
	mustStep(t, q, policy.ID, 2, 300, "user", userB.ID)
	mustStep(t, q, policy.ID, 3, 300, "user", userC.ID)

	svc, err := q.CreateService(ctx, sqlc.CreateServiceParams{
		Name:                   "checkout",
		EscalationPolicyID:     policy.ID,
		AggregateWindowSeconds: 300,
		IgnoreLabels:           []string{},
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
	h := &engineHarness{
		Engine:        NewEngine(db),
		t:             t,
		db:            db,
		queries:       q,
		queue:         jobs.New(db),
		policyID:      policy.ID,
		serviceID:     svc.ID,
		adminID:       admin.ID,
		userA:         userA.ID,
		userB:         userB.ID,
		userC:         userC.ID,
		integrationID: integration.ID,
		now:           now,
	}
	h.Engine.now = func() time.Time { return h.now }
	return h
}

func mustUser(t *testing.T, q *sqlc.Queries, username, role string) sqlc.User {
	t.Helper()
	hash, err := auth.HashPassword("pass")
	if err != nil {
		t.Fatal(err)
	}
	user, err := q.CreateUser(context.Background(), sqlc.CreateUserParams{
		Username:     username,
		PasswordHash: hash,
		DisplayName:  username,
		Role:         role,
	})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func mustStep(t *testing.T, q *sqlc.Queries, policyID pgtype.UUID, order, wait int32, targetType string, targetID pgtype.UUID) {
	t.Helper()
	if _, err := q.CreateEscalationStep(context.Background(), sqlc.CreateEscalationStepParams{
		PolicyID:    policyID,
		StepOrder:   order,
		WaitSeconds: wait,
		TargetType:  targetType,
		TargetID:    targetID,
	}); err != nil {
		t.Fatal(err)
	}
}

func (h *engineHarness) createIncident(status string) string {
	h.t.Helper()
	now := pgtype.Timestamptz{Time: h.now, Valid: true}
	inc, err := h.queries.CreateIncident(context.Background(), sqlc.CreateIncidentParams{
		ServiceID:       h.serviceID,
		Fingerprint:     "fp-" + status + "-" + h.now.Format("150405.000"),
		Title:           "checkout down",
		Severity:        "P1",
		Status:          status,
		OccurrenceCount: 1,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.queries.CreateIncidentEvent(context.Background(), sqlc.CreateIncidentEventParams{
		IncidentID: inc.ID,
		Source:     "system",
		Action:     "triggered",
		Detail:     []byte(`{}`),
	}); err != nil {
		h.t.Fatal(err)
	}
	return formatUUID(inc.ID)
}

func (h *engineHarness) incident(id string) sqlc.Incident {
	h.t.Helper()
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		h.t.Fatal(err)
	}
	inc, err := h.queries.GetIncident(context.Background(), uid)
	if err != nil {
		h.t.Fatal(err)
	}
	return inc
}

func (h *engineHarness) setStatus(id, status string) {
	h.t.Helper()
	if _, err := h.db.Exec(context.Background(), `update incidents set status = $2, version = version + 1, updated_at = now() where id = $1`, id, status); err != nil {
		h.t.Fatal(err)
	}
}

func (h *engineHarness) events(id, action string) []map[string]any {
	h.t.Helper()
	rows, err := h.db.Query(context.Background(), `
		select detail from incident_events
		where incident_id = $1 and action = $2
		order by created_at, id`, id, action)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			h.t.Fatal(err)
		}
		var detail map[string]any
		if err := json.Unmarshal(raw, &detail); err != nil {
			h.t.Fatal(err)
		}
		out = append(out, detail)
	}
	return out
}

func (h *engineHarness) jobsByKind(kind string) []jobs.Job {
	h.t.Helper()
	rows, err := h.db.Query(context.Background(), `
		select id, kind, payload, run_at, locked_at, attempts, last_error, unique_key, created_at
		from jobs where kind = $1 order by run_at, created_at`, kind)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var out []jobs.Job
	for rows.Next() {
		var (
			id        pgtype.UUID
			k         string
			payload   []byte
			runAt     pgtype.Timestamptz
			lockedAt  pgtype.Timestamptz
			attempts  int32
			lastError pgtype.Text
			uniqueKey pgtype.Text
			createdAt pgtype.Timestamptz
		)
		if err := rows.Scan(&id, &k, &payload, &runAt, &lockedAt, &attempts, &lastError, &uniqueKey, &createdAt); err != nil {
			h.t.Fatal(err)
		}
		job := jobs.Job{Kind: k, Payload: payload, RunAt: runAt.Time, Attempts: int(attempts)}
		if uniqueKey.Valid {
			job.UniqueKey = uniqueKey.String
		}
		out = append(out, job)
	}
	return out
}

func (h *engineHarness) dueNow() {
	h.t.Helper()
	if _, err := h.db.Exec(context.Background(), `update jobs set run_at = now() - interval '1 second' where locked_at is null`); err != nil {
		h.t.Fatal(err)
	}
}

func (h *engineHarness) notifiedUsers(id string) []string {
	h.t.Helper()
	var users []string
	for _, detail := range h.events(id, "notified") {
		raw, _ := detail["user_ids"].([]any)
		for _, item := range raw {
			if s, ok := item.(string); ok {
				users = append(users, s)
			}
		}
	}
	return users
}

func (h *engineHarness) notifiedByReason(id, reason string) []map[string]any {
	h.t.Helper()
	var out []map[string]any
	for _, detail := range h.events(id, "notified") {
		if got, _ := detail["reason"].(string); got == reason {
			out = append(out, detail)
		}
	}
	return out
}

func (h *engineHarness) upsertJob(kind, uniqueKey string, payload map[string]any, runAt time.Time) {
	h.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values ($1, $2, $3, $4)
		on conflict (unique_key) do update
		set kind = excluded.kind,
		    payload = excluded.payload,
		    run_at = excluded.run_at,
		    locked_at = null,
		    attempts = 0,
		    last_error = null
	`, kind, raw, runAt.UTC(), uniqueKey); err != nil {
		h.t.Fatal(err)
	}
}

func TestNotifyStepRecordsTimelineWithoutCredentials(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := NotifyStep(context.Background(), id, 1); err != nil {
		t.Fatal(err)
	}
	events := h.events(id, "notified")
	if len(events) != 1 {
		t.Fatalf("notified events = %d, want 1", len(events))
	}
	users := h.notifiedUsers(id)
	if len(users) != 1 || users[0] != formatUUID(h.userA) {
		t.Fatalf("notified users = %v, want alice", users)
	}
	notifyJobs := h.jobsByKind("notify")
	if len(notifyJobs) != 1 {
		t.Fatalf("notify jobs = %d, want 1", len(notifyJobs))
	}
}

func TestNotifyStepDedupsSameUserInBatch(t *testing.T) {
	h := newEngine(t)
	if _, err := h.db.Exec(context.Background(), `delete from escalation_steps where policy_id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}
	team, err := h.queries.CreateTeam(context.Background(), "sre")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.queries.AddTeamMember(context.Background(), sqlc.AddTeamMemberParams{TeamID: team.ID, UserID: h.userA}); err != nil {
		t.Fatal(err)
	}
	if err := h.queries.AddTeamMember(context.Background(), sqlc.AddTeamMemberParams{TeamID: team.ID, UserID: h.userB}); err != nil {
		t.Fatal(err)
	}
	mustStep(t, h.queries, h.policyID, 1, 300, "team", team.ID)

	id := h.createIncident("Triggered")
	if err := h.NotifyStep(context.Background(), id, 1); err != nil {
		t.Fatal(err)
	}
	users := h.notifiedUsers(id)
	if len(users) != 2 {
		t.Fatalf("notified users = %v, want 2 unique team members", users)
	}
	seen := map[string]int{}
	for _, user := range users {
		seen[user]++
		if seen[user] > 1 {
			t.Fatalf("user %s notified more than once in one batch", user)
		}
	}
}

func TestStartTriggeredNotifiesFirstLevelAndSchedulesNext(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	users := h.notifiedUsers(id)
	if len(users) != 1 || users[0] != formatUUID(h.userA) {
		t.Fatalf("first notify = %v, want alice", users)
	}
	escalateJobs := h.jobsByKind("escalate")
	if len(escalateJobs) != 1 {
		t.Fatalf("escalate jobs = %d, want 1", len(escalateJobs))
	}
	wait := escalateJobs[0].RunAt.Sub(h.now)
	if wait < 4*time.Minute || wait > 6*time.Minute {
		t.Fatalf("next wait = %s, want about 5 minutes", wait)
	}
}

func TestUnackedEscalatesToNextLevel(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	users := h.notifiedUsers(id)
	if len(users) != 2 || users[1] != formatUUID(h.userB) {
		t.Fatalf("after first wait notified = %v, want alice then bob", users)
	}
}

func TestSameUniqueKeyDoesNotEscalateTwice(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if got := len(h.events(id, "notified")); got != 1 {
		t.Fatalf("notified events = %d, want 1 after duplicate start", got)
	}
	if _, err := h.db.Exec(context.Background(), `update jobs set run_at = now() - interval '1 second' where kind = 'escalate' and locked_at is null`); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var job jobs.Job
	for _, item := range claimed {
		if item.Kind == "escalate" {
			job = item
		}
	}
	if job.Kind != "escalate" {
		t.Fatal("expected escalate job")
	}
	if err := h.HandleJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if err := h.HandleJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if got := len(h.events(id, "notified")); got != 2 {
		t.Fatalf("notified events = %d, want 2 after retry", got)
	}
}

func TestAckStartsThirtyMinuteTimeoutThenLastLevel(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = now(), version = version + 1
		where id = $1`, id, h.userA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.OnAck(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	timeoutJobs := h.jobsByKind("ack_timeout")
	if len(timeoutJobs) != 1 {
		t.Fatalf("ack_timeout jobs = %d, want 1", len(timeoutJobs))
	}
	wait := timeoutJobs[0].RunAt.Sub(h.now)
	if wait < 29*time.Minute || wait > 31*time.Minute {
		t.Fatalf("ack timeout wait = %s, want about 30 minutes", wait)
	}

	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	users := h.notifiedUsers(id)
	foundAssignee := false
	for _, u := range users {
		if u == formatUUID(h.userA) {
			foundAssignee = true
		}
	}
	if !foundAssignee {
		t.Fatalf("ack timeout should notify assignee, got %v", users)
	}
	escalateJobs := h.jobsByKind("ack_escalate")
	if len(escalateJobs) != 1 {
		t.Fatalf("ack_escalate jobs = %d, want 1", len(escalateJobs))
	}
	wait = escalateJobs[0].RunAt.Sub(h.now)
	if wait < 14*time.Minute || wait > 16*time.Minute {
		t.Fatalf("ack escalate wait = %s, want about 15 minutes", wait)
	}

	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	users = h.notifiedUsers(id)
	if users[len(users)-1] != formatUUID(h.userC) {
		t.Fatalf("after +15m last notify = %v, want carol", users)
	}
}

func TestLastLevelLoopsFirstLevelOnceThenKeepsTriggered(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		h.dueNow()
		if err := h.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	inc := h.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", inc.Status)
	}
	notified := h.events(id, "notified")
	if len(notified) != 6 {
		t.Fatalf("notified count = %d, want 6 (3 levels + 1 loop)", len(notified))
	}
	if pending := h.jobsByKind("escalate"); len(pending) != 0 {
		t.Fatalf("pending escalate jobs = %d, want 0 after loop ends", len(pending))
	}
}

func TestSnoozeExpiryReturnsTriggeredAndNotifiesOnCall(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Snoozed")
	if _, err := h.db.Exec(context.Background(), `
		update incidents set assignee_id = $2, snoozed_until = $3 where id = $1`,
		id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	inc := h.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", inc.Status)
	}
	users := h.notifiedUsers(id)
	if len(users) == 0 || users[0] != formatUUID(h.userA) {
		t.Fatalf("snooze expiry notify = %v, want current on-call alice", users)
	}
}

func TestClaimedEscalateRechecksIncidentStatus(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `update jobs set run_at = now() - interval '1 second' where kind = 'escalate' and locked_at is null`); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var escalateJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "escalate" {
			escalateJob = job
		}
	}
	if escalateJob.Kind != "escalate" {
		t.Fatalf("claimed = %+v, want escalate job", claimed)
	}
	h.setStatus(id, "Acknowledged")
	if err := h.HandleJob(context.Background(), escalateJob); err != nil {
		t.Fatal(err)
	}
	if got := len(h.events(id, "notified")); got != 1 {
		t.Fatalf("notified events = %d, want 1 (skip claimed job after ack)", got)
	}
}

func TestWorkerConsumesProcessAlertAndStartsEscalation(t *testing.T) {
	h := newEngine(t)
	alert, err := h.queries.CreateAlert(context.Background(), sqlc.CreateAlertParams{
		IntegrationID: h.integrationID,
		Fingerprint:   "fp-worker",
		ServiceID:     h.serviceID,
		Title:         "HighError",
		Severity:      "P2",
		Status:        "firing",
		Labels:        []byte(`{"alertname":"HighError"}`),
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: h.now, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: h.now, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "process_alert", "", map[string]any{"alert_id": formatUUID(alert.ID)}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var incidentID, status string
	if err := h.db.QueryRow(context.Background(), `select id::text, status from incidents`).Scan(&incidentID, &status); err != nil {
		t.Fatal(err)
	}
	if status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", status)
	}
	if got := len(h.events(incidentID, "notified")); got != 1 {
		t.Fatalf("notified events = %d, want 1 after process_alert", got)
	}
}

func TestWorkerConsumesLiftSilenceAndStartsEscalation(t *testing.T) {
	h := newEngine(t)
	alert, err := h.queries.CreateAlert(context.Background(), sqlc.CreateAlertParams{
		IntegrationID: h.integrationID,
		Fingerprint:   "fp-silence",
		ServiceID:     h.serviceID,
		Title:         "HighError",
		Severity:      "P2",
		Status:        "firing",
		Labels:        []byte(`{"alertname":"HighError"}`),
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: h.now, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: h.now, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := pgtype.Timestamptz{Time: h.now, Valid: true}
	inc, err := h.queries.CreateIncident(context.Background(), sqlc.CreateIncidentParams{
		ServiceID:       h.serviceID,
		Fingerprint:     "fp-silence",
		Title:           "HighError",
		Severity:        "P2",
		Status:          "Suppressed",
		OccurrenceCount: 1,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.queries.AttachAlertToIncident(context.Background(), sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "lift_silence", "lift_silence:test", map[string]any{"silence_id": "test"}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := h.incident(formatUUID(inc.ID))
	if got.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after lift", got.Status)
	}
	if n := len(h.events(formatUUID(inc.ID), "notified")); n != 1 {
		t.Fatalf("notified events = %d, want 1 after silence lift", n)
	}
}

func TestDrainPicksDueJobsAfterRestart(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	h.dueNow()
	restarted := NewEngine(h.db)
	restarted.now = func() time.Time { return h.now }
	if err := restarted.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(h.events(id, "notified")); got != 2 {
		t.Fatalf("notified events = %d, want 2 after restart drain", got)
	}
}

func TestSnoozeExpiryNotifiesOnCallWhenDifferentFromPolicyStep1(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Snoozed")
	if _, err := h.db.Exec(context.Background(), `
		update incidents set assignee_id = $2, snoozed_until = $3 where id = $1`,
		id, h.userB, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	inc := h.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", inc.Status)
	}
	users := h.notifiedUsers(id)
	foundOnCall := false
	for _, user := range users {
		if user == formatUUID(h.userB) {
			foundOnCall = true
		}
	}
	if !foundOnCall {
		t.Fatalf("snooze expiry notify = %v, want current on-call bob (policy step 1 is alice)", users)
	}
}

func TestMaybeStartOpenRetriesAfterFailedEscalationStart(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if _, err := h.db.Exec(context.Background(), `alter table jobs rename to jobs_tdd_bak`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.db.Exec(context.Background(), `
			do $$ begin
				if exists (select 1 from information_schema.tables where table_name = 'jobs_tdd_bak')
				   and not exists (select 1 from information_schema.tables where table_name = 'jobs') then
					alter table jobs_tdd_bak rename to jobs;
				end if;
			end $$`)
	})
	if err := h.Start(context.Background(), id); err == nil {
		t.Fatal("start should fail when jobs table is unavailable")
	}
	if got := len(h.events(id, "escalation_started")); got != 0 {
		t.Fatalf("escalation_started events = %d, want 0 after failed start", got)
	}
	if _, err := h.db.Exec(context.Background(), `alter table jobs_tdd_bak rename to jobs`); err != nil {
		t.Fatal(err)
	}
	if err := h.MaybeStartOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(h.events(id, "notified")); got != 1 {
		t.Fatalf("notified events = %d, want 1 after MaybeStartOpen retry", got)
	}
	if got := len(h.jobsByKind("escalate")); got != 1 {
		t.Fatalf("escalate jobs = %d, want 1 after MaybeStartOpen retry", got)
	}
	if got := len(h.events(id, "escalation_started")); got != 1 {
		t.Fatalf("escalation_started events = %d, want 1 after successful retry", got)
	}
}

func TestWorkerEnqueuesMissingAckTimeoutAfterAck(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = now(), version = version + 1
		where id = $1`, id, h.userA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if got := len(h.jobsByKind("ack_timeout")); got != 0 {
		t.Fatalf("ack_timeout jobs = %d, want 0 before recovery", got)
	}
	if err := h.MaybeStartOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	timeoutJobs := h.jobsByKind("ack_timeout")
	if len(timeoutJobs) != 1 {
		t.Fatalf("ack_timeout jobs = %d, want 1 after worker recovery", len(timeoutJobs))
	}
}

func TestClaimedEscalateRechecksCycleAfterUnack(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `update jobs set run_at = now() - interval '1 second' where kind = 'escalate' and locked_at is null`); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var escalateJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "escalate" {
			escalateJob = job
		}
	}
	if escalateJob.Kind != "escalate" {
		t.Fatalf("claimed = %+v, want escalate job", claimed)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = now(), version = version + 1
		where id = $1`, id, h.userA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Triggered', assignee_id = null, acknowledged_at = null, version = version + 1
		where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateIncidentEvent(context.Background(), sqlc.CreateIncidentEventParams{
		IncidentID: h.incident(id).ID,
		Source:     "ui",
		Action:     "unack",
		Detail:     []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.MaybeStart(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	before := h.notifiedUsers(id)
	if err := h.HandleJob(context.Background(), escalateJob); err != nil {
		t.Fatal(err)
	}
	after := h.notifiedUsers(id)
	if len(after) != len(before) {
		t.Fatalf("old-cycle escalate fired after unack: before %v after %v", before, after)
	}
	for _, user := range after[len(before):] {
		if user == formatUUID(h.userB) {
			t.Fatalf("old-cycle step notified bob after unack: %v", after)
		}
	}
}

func TestDrainLeavesNotifyJobsForSender(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	notifyJobs := h.jobsByKind("notify")
	if len(notifyJobs) != 1 {
		t.Fatalf("notify jobs = %d, want 1 after start", len(notifyJobs))
	}
	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(h.jobsByKind("notify")); got != 0 {
		t.Fatalf("notify jobs remaining = %d, want 0 after sender drain", got)
	}
}

func TestNotifyUsersDoesNotWriteEventBeforeEnqueue(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if _, err := h.db.Exec(context.Background(), `alter table jobs rename to jobs_tdd_bak`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.db.Exec(context.Background(), `
			do $$ begin
				if exists (select 1 from information_schema.tables where table_name = 'jobs_tdd_bak')
				   and not exists (select 1 from information_schema.tables where table_name = 'jobs') then
					alter table jobs_tdd_bak rename to jobs;
				end if;
			end $$`)
	})
	if err := h.NotifyStep(context.Background(), id, 1); err == nil {
		t.Fatal("notify should fail when jobs table is unavailable")
	}
	if got := len(h.events(id, "notified")); got != 0 {
		t.Fatalf("notified events = %d, want 0 before notify jobs are enqueued", got)
	}
}

func TestNotifyRetryEnqueuesMissingJobsDespiteNotifiedEvent(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.NotifyStep(context.Background(), id, 1); err != nil {
		t.Fatal(err)
	}
	if got := len(h.jobsByKind("notify")); got != 1 {
		t.Fatalf("notify jobs = %d, want 1 after first notify", got)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where kind = 'notify'`); err != nil {
		t.Fatal(err)
	}
	if err := h.NotifyStep(context.Background(), id, 1); err != nil {
		t.Fatal(err)
	}
	if got := len(h.jobsByKind("notify")); got != 1 {
		t.Fatalf("notify jobs = %d, want 1 after retry with existing notified event", got)
	}
	if got := len(h.events(id, "notified")); got != 1 {
		t.Fatalf("notified events = %d, want 1 after retry", got)
	}
}

func TestSnoozeExpiryUpdatesStatusAndEventInOneTransaction(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Snoozed")
	if _, err := h.db.Exec(context.Background(), `
		update incidents set assignee_id = $2, snoozed_until = $3 where id = $1`,
		id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		create or replace function fail_snooze_expired() returns trigger as $$
		begin
			if new.action = 'snooze_expired' then
				raise exception 'fail snooze_expired';
			end if;
			return new;
		end;
		$$ language plpgsql`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		drop trigger if exists fail_snooze_expired on incident_events;
		create trigger fail_snooze_expired
		before insert on incident_events
		for each row execute function fail_snooze_expired()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.db.Exec(context.Background(), `drop trigger if exists fail_snooze_expired on incident_events`)
		_, _ = h.db.Exec(context.Background(), `drop function if exists fail_snooze_expired()`)
	})
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DrainOnce(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	inc := h.incident(id)
	if inc.Status != "Snoozed" {
		t.Fatalf("status = %s, want Snoozed after transactional snooze_expired failure", inc.Status)
	}
	if got := len(h.events(id, "snooze_expired")); got != 0 {
		t.Fatalf("snooze_expired events = %d, want 0 after failed write", got)
	}
}

func TestSnoozeExpiryZeroRowUpdateReReadsAndExits(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Snoozed")
	if _, err := h.db.Exec(context.Background(), `
		update incidents set assignee_id = $2, snoozed_until = $3 where id = $1`,
		id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		create or replace function skip_snooze_update() returns trigger as $$
		begin
			return null;
		end;
		$$ language plpgsql`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		drop trigger if exists skip_snooze_update on incidents;
		create trigger skip_snooze_update
		before update on incidents
		for each row
		when (old.status = 'Snoozed')
		execute function skip_snooze_update()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.db.Exec(context.Background(), `drop trigger if exists skip_snooze_update on incidents`)
		_, _ = h.db.Exec(context.Background(), `drop function if exists skip_snooze_update()`)
	})
	if err := h.HandleJob(context.Background(), jobs.Job{
		Kind:    "snooze",
		Payload: []byte(`{"incident_id":"` + id + `"}`),
	}); err != nil {
		t.Fatal(err)
	}
	inc := h.incident(id)
	if inc.Status != "Snoozed" {
		t.Fatalf("status = %s, want Snoozed after 0-row expiry update", inc.Status)
	}
	if got := len(h.events(id, "snooze_expired")); got != 0 {
		t.Fatalf("snooze_expired events = %d, want 0 after 0-row update", got)
	}
	if got := len(h.events(id, "notified")); got != 0 {
		t.Fatalf("notified events = %d, want 0 after 0-row update exit", got)
	}
}

func TestSnoozeExpiryRetryContinuesWhenTriggered(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Snoozed")
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Triggered', assignee_id = $2, snoozed_until = null, version = version + 1
		where id = $1`, id, h.userA); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(h.events(id, "snooze_expired")); got == 0 {
		t.Fatal("retry found Triggered without completing snooze expiry recovery")
	}
	users := h.notifiedUsers(id)
	foundOnCall := false
	for _, user := range users {
		if user == formatUUID(h.userA) {
			foundOnCall = true
		}
	}
	if !foundOnCall {
		t.Fatalf("snooze retry notify = %v, want current on-call alice", users)
	}
	if got := len(h.events(id, "escalation_started")); got == 0 {
		t.Fatal("snooze retry did not complete MaybeStart")
	}
}

func TestClaimedAckTimeoutRechecksCycle(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = $3, version = version + 1
		where id = $1`, id, h.userA, h.now); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.OnAck(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `update jobs set run_at = now() - interval '1 second' where kind = 'ack_timeout' and locked_at is null`); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var timeoutJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "ack_timeout" {
			timeoutJob = job
		}
	}
	if timeoutJob.Kind != "ack_timeout" {
		t.Fatalf("claimed = %+v, want ack_timeout job", claimed)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Triggered', assignee_id = null, acknowledged_at = null, version = version + 1
		where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateIncidentEvent(context.Background(), sqlc.CreateIncidentEventParams{
		IncidentID: h.incident(id).ID,
		Source:     "ui",
		Action:     "unack",
		Detail:     []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.MaybeStart(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = $3, version = version + 1
		where id = $1`, id, h.userA, h.now); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.OnAck(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	before := h.events(id, "notified")
	if err := h.HandleJob(context.Background(), timeoutJob); err != nil {
		t.Fatal(err)
	}
	after := h.events(id, "notified")
	if len(after) != len(before) {
		t.Fatalf("old-cycle ack_timeout fired after re-ack: before %d after %d", len(before), len(after))
	}
	if got := len(h.jobsByKind("ack_escalate")); got != 0 {
		t.Fatalf("ack_escalate jobs = %d, want 0 after stale ack_timeout", got)
	}
}

func TestClaimedAckEscalateRechecksCycle(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = $3, version = version + 1
		where id = $1`, id, h.userA, h.now); err != nil {
		t.Fatal(err)
	}
	cycle, err := h.currentCycle(context.Background(), h.incident(id).ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "ack_escalate", "ack_escalate:"+id+":old", map[string]any{
		"incident_id": id,
		"cycle":       cycle,
	}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var escalateJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "ack_escalate" {
			escalateJob = job
		}
	}
	if escalateJob.Kind != "ack_escalate" {
		t.Fatalf("claimed = %+v, want ack_escalate job", claimed)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Triggered', assignee_id = null, acknowledged_at = null, version = version + 1
		where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateIncidentEvent(context.Background(), sqlc.CreateIncidentEventParams{
		IncidentID: h.incident(id).ID,
		Source:     "ui",
		Action:     "unack",
		Detail:     []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.MaybeStart(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = $3, version = version + 1
		where id = $1`, id, h.userA, h.now); err != nil {
		t.Fatal(err)
	}
	before := h.notifiedUsers(id)
	if err := h.HandleJob(context.Background(), escalateJob); err != nil {
		t.Fatal(err)
	}
	after := h.notifiedUsers(id)
	if len(after) != len(before) {
		t.Fatalf("old-cycle ack_escalate fired after re-ack: before %v after %v", before, after)
	}
	for _, user := range after[len(before):] {
		if user == formatUUID(h.userC) {
			t.Fatalf("old-cycle ack_escalate notified last level carol: %v", after)
		}
	}
}

func TestAckTimeoutRecoveryUsesAcknowledgedAt(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	ackedAt := h.now.Add(-20 * time.Minute)
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = $3, version = version + 1
		where id = $1`, id, h.userA, ackedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.MaybeStartOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	timeoutJobs := h.jobsByKind("ack_timeout")
	if len(timeoutJobs) != 1 {
		t.Fatalf("ack_timeout jobs = %d, want 1 after recovery", len(timeoutJobs))
	}
	want := ackedAt.Add(30 * time.Minute)
	delta := timeoutJobs[0].RunAt.Sub(want)
	if delta < -2*time.Second || delta > 2*time.Second {
		t.Fatalf("ack_timeout run_at = %s, want acknowledged_at + 30m (%s)", timeoutJobs[0].RunAt, want)
	}
}

func TestAckTimeoutRecoveryRunsImmediatelyWhenPastDue(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	ackedAt := h.now.Add(-40 * time.Minute)
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Acknowledged', assignee_id = $2, acknowledged_at = $3, version = version + 1
		where id = $1`, id, h.userA, ackedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `delete from jobs where payload->>'incident_id' = $1 and locked_at is null`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.MaybeStartOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	timeoutJobs := h.jobsByKind("ack_timeout")
	if len(timeoutJobs) != 1 {
		t.Fatalf("ack_timeout jobs = %d, want 1 after recovery", len(timeoutJobs))
	}
	if timeoutJobs[0].RunAt.After(h.now.Add(2 * time.Second)) {
		t.Fatalf("ack_timeout run_at = %s, want immediate (<= now %s)", timeoutJobs[0].RunAt, h.now)
	}
}

func TestSnoozeExpiryRetryAfterSuccessDoesNotRenotify(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Snoozed', assignee_id = $2, snoozed_until = $3, version = version + 1
		where id = $1`, id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var snoozeJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "snooze" {
			snoozeJob = job
		}
	}
	if snoozeJob.Kind != "snooze" {
		t.Fatalf("claimed = %+v, want snooze job", claimed)
	}
	if err := h.HandleJob(context.Background(), snoozeJob); err != nil {
		t.Fatal(err)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 1 {
		t.Fatalf("snooze_expired notified events = %d, want 1 after first run", got)
	}
	if got := len(h.events(id, "escalation_started")); got != 2 {
		t.Fatalf("escalation_started events = %d, want 2 after snooze expiry MaybeStart", got)
	}

	if err := h.HandleJob(context.Background(), snoozeJob); err != nil {
		t.Fatal(err)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 1 {
		t.Fatalf("snooze_expired notified events = %d, want 1 after at-least-once retry", got)
	}
	if got := len(h.events(id, "escalation_started")); got != 2 {
		t.Fatalf("escalation_started events = %d, want 2 after retry", got)
	}

	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Snoozed', assignee_id = $2, snoozed_until = $3, version = version + 1
		where id = $1`, id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateIncidentEvent(context.Background(), sqlc.CreateIncidentEventParams{
		IncidentID: h.incident(id).ID,
		Source:     "ui",
		Action:     "snooze",
		Detail:     []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id+":again", map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 2 {
		t.Fatalf("snooze_expired notified events = %d, want 2 after genuine re-snooze expiry", got)
	}
}

func TestSnoozeRescheduleSurvivesCompleteAfterExpiry(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Snoozed', assignee_id = $2, snoozed_until = $3, version = version + 1
		where id = $1`, id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	h.upsertJob("snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second))
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var snoozeJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "snooze" {
			snoozeJob = job
		}
	}
	if snoozeJob.Kind != "snooze" {
		t.Fatalf("claimed = %+v, want snooze job", claimed)
	}
	if err := h.HandleJob(context.Background(), snoozeJob); err != nil {
		t.Fatal(err)
	}
	if h.incident(id).Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after snooze expiry", h.incident(id).Status)
	}

	rescheduleAt := h.now.Add(15 * time.Minute)
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Snoozed', assignee_id = $2, snoozed_until = $3, version = version + 1
		where id = $1`, id, h.userA, rescheduleAt); err != nil {
		t.Fatal(err)
	}
	h.upsertJob("snooze", "snooze:"+id, map[string]any{"incident_id": id}, rescheduleAt)
	if err := h.queue.Complete(context.Background(), snoozeJob.ID); err != nil {
		t.Fatal(err)
	}

	var remaining int
	if err := h.db.QueryRow(context.Background(), `
		select count(*) from jobs where unique_key = $1
	`, "snooze:"+id).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("snooze jobs = %d, want 1 after Complete of rescheduled job", remaining)
	}
	var runAt time.Time
	if err := h.db.QueryRow(context.Background(), `
		select run_at from jobs where unique_key = $1
	`, "snooze:"+id).Scan(&runAt); err != nil {
		t.Fatal(err)
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("rescheduled run_at = %s, want %s", runAt.UTC(), rescheduleAt)
	}
}

func TestClaimedSnoozeDoesNotExpireAfterReschedule(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Triggered")
	if err := h.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Snoozed', assignee_id = $2, snoozed_until = $3, version = version + 1
		where id = $1`, id, h.userA, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	h.upsertJob("snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second))
	claimed, err := h.queue.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var snoozeJob jobs.Job
	for _, job := range claimed {
		if job.Kind == "snooze" {
			snoozeJob = job
		}
	}
	if snoozeJob.Kind != "snooze" {
		t.Fatalf("claimed = %+v, want snooze job", claimed)
	}

	rescheduleAt := h.now.Add(15 * time.Minute)
	if _, err := h.db.Exec(context.Background(), `
		update incidents
		set status = 'Snoozed', assignee_id = $2, snoozed_until = $3, version = version + 1
		where id = $1`, id, h.userA, rescheduleAt); err != nil {
		t.Fatal(err)
	}
	h.upsertJob("snooze", "snooze:"+id, map[string]any{"incident_id": id}, rescheduleAt)

	if err := h.HandleJob(context.Background(), snoozeJob); err != nil {
		t.Fatal(err)
	}
	inc := h.incident(id)
	if inc.Status != "Snoozed" {
		t.Fatalf("status = %s, want Snoozed after claimed handler ran before rescheduled due time", inc.Status)
	}
	if !inc.SnoozedUntil.Valid || inc.SnoozedUntil.Time.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("snoozed_until = %v, want %s", inc.SnoozedUntil, rescheduleAt)
	}
	if got := len(h.events(id, "snooze_expired")); got != 0 {
		t.Fatalf("snooze_expired events = %d, want 0 before rescheduled due time", got)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 0 {
		t.Fatalf("snooze_expired notified events = %d, want 0 before rescheduled due time", got)
	}

	if err := h.queue.Complete(context.Background(), snoozeJob.ID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := h.db.QueryRow(context.Background(), `
		select count(*) from jobs where unique_key = $1
	`, "snooze:"+id).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("snooze jobs = %d, want 1 so the rescheduled job can fire later", remaining)
	}

	h.now = rescheduleAt.Add(time.Second)
	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	inc = h.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after genuine rescheduled snooze expiry", inc.Status)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 1 {
		t.Fatalf("snooze_expired notified events = %d, want 1 after genuine due expiry", got)
	}
}

func TestClaimedSnoozeNotDueIsRescheduledNotCompleted(t *testing.T) {
	h := newEngine(t)
	id := h.createIncident("Snoozed")
	snoozedUntil := h.now.Add(15 * time.Minute)
	if _, err := h.db.Exec(context.Background(), `
		update incidents set assignee_id = $2, snoozed_until = $3 where id = $1`,
		id, h.userA, snoozedUntil); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(context.Background(), "snooze", "snooze:"+id, map[string]any{"incident_id": id}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, err := h.DrainOnce(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	inc := h.incident(id)
	if inc.Status != "Snoozed" {
		t.Fatalf("status = %s, want Snoozed when claimed before process due time", inc.Status)
	}
	if got := len(h.events(id, "snooze_expired")); got != 0 {
		t.Fatalf("snooze_expired events = %d, want 0 before due time", got)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 0 {
		t.Fatalf("snooze_expired notified events = %d, want 0 before due time", got)
	}

	var remaining int
	if err := h.db.QueryRow(context.Background(), `
		select count(*) from jobs where unique_key = $1
	`, "snooze:"+id).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("snooze jobs = %d, want 1 after early claim so expiry can fire later", remaining)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := h.db.QueryRow(context.Background(), `
		select run_at, locked_at from jobs where unique_key = $1
	`, "snooze:"+id).Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("early-claimed snooze job should be unlocked for a later claim")
	}
	if runAt.UTC().Sub(snoozedUntil).Abs() > time.Second {
		t.Fatalf("run_at = %s, want snoozed_until %s", runAt.UTC(), snoozedUntil)
	}

	h.now = snoozedUntil.Add(time.Second)
	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	inc = h.incident(id)
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after genuine snooze expiry", inc.Status)
	}
	if got := len(h.notifiedByReason(id, "snooze_expired")); got != 1 {
		t.Fatalf("snooze_expired notified events = %d, want 1 after genuine due expiry", got)
	}
}

func TestClaimedLiftSilenceNotDueIsRescheduledNotCompleted(t *testing.T) {
	h := newEngine(t)
	alert, err := h.queries.CreateAlert(context.Background(), sqlc.CreateAlertParams{
		IntegrationID: h.integrationID,
		Fingerprint:   "fp-silence-early",
		ServiceID:     h.serviceID,
		Title:         "HighError",
		Severity:      "P2",
		Status:        "firing",
		Labels:        []byte(`{"alertname":"HighError"}`),
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: h.now, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: h.now, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := pgtype.Timestamptz{Time: h.now, Valid: true}
	inc, err := h.queries.CreateIncident(context.Background(), sqlc.CreateIncidentParams{
		ServiceID:       h.serviceID,
		Fingerprint:     "fp-silence-early",
		Title:           "HighError",
		Severity:        "P2",
		Status:          "Suppressed",
		OccurrenceCount: 1,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.queries.AttachAlertToIncident(context.Background(), sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		t.Fatal(err)
	}
	endsAt := h.now.Add(time.Hour)
	silence, err := h.queries.CreateSilence(context.Background(), sqlc.CreateSilenceParams{
		ServiceID: h.serviceID,
		Matchers:  []byte(`{"alertname":"HighError"}`),
		StartsAt:  pgtype.Timestamptz{Time: h.now.Add(-time.Hour), Valid: true},
		EndsAt:    pgtype.Timestamptz{Time: endsAt, Valid: true},
		CreatedBy: h.adminID,
		Comment:   "early claim",
	})
	if err != nil {
		t.Fatal(err)
	}
	silenceID := formatUUID(silence.ID)
	if err := h.queue.Enqueue(context.Background(), "lift_silence", "lift_silence:"+silenceID, map[string]any{"silence_id": silenceID}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, err := h.DrainOnce(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	got := h.incident(formatUUID(inc.ID))
	if got.Status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed when lift_silence claimed before silence ends", got.Status)
	}

	var remaining int
	if err := h.db.QueryRow(context.Background(), `
		select count(*) from jobs where unique_key = $1
	`, "lift_silence:"+silenceID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("lift_silence jobs = %d, want 1 after early claim so silence can lift later", remaining)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := h.db.QueryRow(context.Background(), `
		select run_at, locked_at from jobs where unique_key = $1
	`, "lift_silence:"+silenceID).Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("early-claimed lift_silence job should be unlocked for a later claim")
	}
	if runAt.UTC().Sub(endsAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want silence ends_at %s", runAt.UTC(), endsAt)
	}

	if _, err := h.db.Exec(context.Background(), `update silences set ends_at = $2 where id = $1`, silence.ID, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	h.dueNow()
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	got = h.incident(formatUUID(inc.ID))
	if got.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after silence actually ended", got.Status)
	}
	if n := len(h.events(formatUUID(inc.ID), "notified")); n != 1 {
		t.Fatalf("notified events = %d, want 1 after genuine silence lift", n)
	}
}

func installJobsTrigger(t *testing.T, db *store.DB, name, spec, fnBody string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `drop trigger if exists `+name+` on jobs`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `drop function if exists `+name+`()`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `
		create function `+name+`() returns trigger as $$
		begin
			`+fnBody+`
		end;
		$$ language plpgsql`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `create trigger `+name+` `+spec+` on jobs for each row execute function `+name+`()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), `drop trigger if exists `+name+` on jobs`)
		_, _ = db.Exec(context.Background(), `drop function if exists `+name+`()`)
	})
}

func jobLockState(t *testing.T, db *store.DB, uniqueKey string) (runAt time.Time, lockedAt *time.Time, lastError *string) {
	t.Helper()
	if err := db.QueryRow(context.Background(), `
		select run_at, locked_at, last_error from jobs where unique_key = $1
	`, uniqueKey).Scan(&runAt, &lockedAt, &lastError); err != nil {
		t.Fatal(err)
	}
	return runAt, lockedAt, lastError
}

func TestDrainOnceSuccessfulCompleteDeletesJob(t *testing.T) {
	h := newEngine(t)
	ctx := context.Background()
	if err := h.queue.Enqueue(ctx, "escalate", "ok-complete", map[string]any{"incident_id": "00000000-0000-0000-0000-000000000001"}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	n, err := h.DrainOnce(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("drained %d, want 1", n)
	}
	var remaining int
	if err := h.db.QueryRow(ctx, `select count(*) from jobs where unique_key = $1`, "ok-complete").Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("jobs = %d, want 0 after successful Complete", remaining)
	}
}

func TestDrainOnceSuccessfulFailRetriesJob(t *testing.T) {
	h := newEngine(t)
	ctx := context.Background()
	if err := h.queue.Enqueue(ctx, "process_alert", "ok-fail", map[string]any{}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DrainOnce(ctx, 10); err != nil {
		t.Fatal(err)
	}
	runAt, lockedAt, lastError := jobLockState(t, h.db, "ok-fail")
	if lockedAt != nil {
		t.Fatal("successful Fail should unlock the claimed job")
	}
	if lastError == nil || *lastError == "" {
		t.Fatal("successful Fail should record last_error")
	}
	if !runAt.After(h.now) {
		t.Fatalf("run_at = %s, want retry after %s", runAt.UTC(), h.now)
	}
}

func TestDrainOnceUnlocksClaimedJobWhenFailFails(t *testing.T) {
	h := newEngine(t)
	ctx := context.Background()
	if err := h.queue.Enqueue(ctx, "process_alert", "fail-locked", map[string]any{}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	installJobsTrigger(t, h.db, "tdd_fail_job_fail", "before update", `
			if new.last_error is distinct from old.last_error then
				raise exception 'tdd fail update failed';
			end if;
			return new;`)
	if _, err := h.DrainOnce(ctx, 10); err != nil {
		t.Fatal(err)
	}
	_, lockedAt, _ := jobLockState(t, h.db, "fail-locked")
	if lockedAt != nil {
		t.Fatal("job stayed locked after Fail failed; due work cannot retry until worker restart")
	}
	claimed, err := h.queue.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1 after Fail failed so the due job can retry without restart", len(claimed))
	}
}

func TestDrainOnceUnlocksBatchWhenCompleteFails(t *testing.T) {
	h := newEngine(t)
	ctx := context.Background()
	if err := h.queue.Enqueue(ctx, "escalate", "complete-a", map[string]any{"incident_id": "00000000-0000-0000-0000-000000000001"}, h.now.Add(-2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Enqueue(ctx, "escalate", "complete-b", map[string]any{"incident_id": "00000000-0000-0000-0000-000000000002"}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	installJobsTrigger(t, h.db, "tdd_fail_job_complete", "before delete", `
			raise exception 'tdd complete delete failed';
			return old;`)
	if _, err := h.DrainOnce(ctx, 10); err == nil {
		t.Fatal("DrainOnce should return Complete failure")
	}
	_, lockedA, _ := jobLockState(t, h.db, "complete-a")
	_, lockedB, _ := jobLockState(t, h.db, "complete-b")
	if lockedA != nil {
		t.Fatal("current job stayed locked after Complete failed")
	}
	if lockedB != nil {
		t.Fatal("remaining claimed job stayed locked after Complete failed")
	}
	claimed, err := h.queue.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 2 {
		t.Fatalf("claimed %d, want 2 after Complete failed so the batch can retry without restart", len(claimed))
	}
}

func TestDrainOnceUnlockDoesNotOverwriteRescheduledJob(t *testing.T) {
	h := newEngine(t)
	ctx := context.Background()
	if err := h.queue.Enqueue(ctx, "snooze", "snooze:unlock-guard", map[string]any{"incident_id": "inc-guard"}, h.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := h.queue.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := h.now.Add(15 * time.Minute).UTC()
	if _, err := h.db.Exec(ctx, `
		insert into jobs (kind, payload, run_at, unique_key)
		values ('snooze', '{"incident_id":"inc-guard"}', $1, 'snooze:unlock-guard')
		on conflict (unique_key) do update
		set run_at = excluded.run_at,
		    locked_at = null,
		    attempts = 0,
		    last_error = null
	`, rescheduleAt); err != nil {
		t.Fatal(err)
	}
	if err := h.queue.Unlock(ctx, claimed[0].ID); err != nil {
		t.Fatal(err)
	}
	runAt, lockedAt, _ := jobLockState(t, h.db, "snooze:unlock-guard")
	if lockedAt != nil {
		t.Fatal("rescheduled job should stay unlocked")
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want rescheduled %s (unlock must not overwrite)", runAt.UTC(), rescheduleAt)
	}
}

func (h *engineHarness) createAlert(fingerprint, alertName string) sqlc.Alert {
	h.t.Helper()
	alert, err := h.queries.CreateAlert(context.Background(), sqlc.CreateAlertParams{
		IntegrationID: h.integrationID,
		Fingerprint:   fingerprint,
		ServiceID:     h.serviceID,
		Title:         alertName,
		Severity:      "P2",
		Status:        "firing",
		Labels:        []byte(`{"alertname":"` + alertName + `"}`),
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: h.now, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: h.now, Valid: true},
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return alert
}

func (h *engineHarness) processAlert(fingerprint, alertName string) string {
	h.t.Helper()
	alert := h.createAlert(fingerprint, alertName)
	if err := h.queue.Enqueue(context.Background(), "process_alert", "", map[string]any{"alert_id": formatUUID(alert.ID)}, h.now.Add(-time.Second)); err != nil {
		h.t.Fatal(err)
	}
	if err := h.Drain(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	var incidentID string
	if err := h.db.QueryRow(context.Background(), `
		select incident_id::text from incident_alerts where alert_id = $1
	`, alert.ID).Scan(&incidentID); err != nil {
		h.t.Fatal(err)
	}
	return incidentID
}

func (h *engineHarness) seedRecentIncidents(n int) {
	h.t.Helper()
	now := pgtype.Timestamptz{Time: h.now, Valid: true}
	for i := 0; i < n; i++ {
		if _, err := h.queries.CreateIncident(context.Background(), sqlc.CreateIncidentParams{
			ServiceID:       h.serviceID,
			Fingerprint:     "fp-seed-" + h.now.Format("150405.000") + "-" + string(rune('a'+i)),
			Title:           "seed",
			Severity:        "P2",
			Status:          "Resolved",
			OccurrenceCount: 1,
			CreatedAt:       now,
			UpdatedAt:       now,
		}); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *engineHarness) firstLevelNotifyCount(id string) int {
	h.t.Helper()
	n := 0
	for _, detail := range h.events(id, "notified") {
		step, _ := detail["step"].(float64)
		if int(step) == 1 {
			n++
		}
	}
	return n
}

func TestFirstStormIncidentStartsEscalation(t *testing.T) {
	h := newEngine(t)
	h.seedRecentIncidents(21)
	id := h.processAlert("fp-storm", "Alert-storm")
	inc := h.incident(id)
	if inc.Title != "告警风暴" {
		t.Fatalf("title = %q, want 告警风暴", inc.Title)
	}
	if got := len(h.events(id, "escalation_started")); got != 1 {
		t.Fatalf("escalation_started events = %d, want 1 for first storm incident", got)
	}
	if got := h.firstLevelNotifyCount(id); got != 1 {
		t.Fatalf("first-level notify count = %d, want 1 for first storm incident", got)
	}
}

func TestStormAttachDoesNotRestartEscalation(t *testing.T) {
	h := newEngine(t)
	h.seedRecentIncidents(21)
	id := h.processAlert("fp-storm", "Alert-storm")
	if h.incident(id).Title != "告警风暴" {
		t.Fatalf("title = %q, want 告警风暴", h.incident(id).Title)
	}
	cycleBefore := len(h.events(id, "escalation_started"))
	notifyBefore := h.firstLevelNotifyCount(id)
	if cycleBefore != 1 {
		t.Fatalf("cycle = %d, want 1 before storm attach", cycleBefore)
	}
	if notifyBefore != 1 {
		t.Fatalf("first-level notify count = %d, want 1 before storm attach", notifyBefore)
	}

	again := h.processAlert("fp-storm-2", "Alert-storm-2")
	if again != id {
		t.Fatalf("storm attach incident = %s, want %s", again, id)
	}
	if got := len(h.events(id, "storm")); got < 2 {
		t.Fatalf("storm events = %d, want at least 2 after attach", got)
	}
	if got := len(h.events(id, "escalation_started")); got != cycleBefore {
		t.Fatalf("cycle = %d, want %d after storm attach", got, cycleBefore)
	}
	if got := h.firstLevelNotifyCount(id); got != notifyBefore {
		t.Fatalf("first-level notify count = %d, want %d after storm attach", got, notifyBefore)
	}
}

func TestStormAttachUnsuppressedStartsEscalation(t *testing.T) {
	h := newEngine(t)
	h.seedRecentIncidents(21)
	now := pgtype.Timestamptz{Time: h.now, Valid: true}
	inc, err := h.queries.CreateIncident(context.Background(), sqlc.CreateIncidentParams{
		ServiceID:       h.serviceID,
		Fingerprint:     "__storm__",
		Title:           "告警风暴",
		Severity:        "P2",
		Status:          "Suppressed",
		OccurrenceCount: 1,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateIncidentEvent(context.Background(), sqlc.CreateIncidentEventParams{
		IncidentID: inc.ID,
		Source:     "system",
		Action:     "storm",
		Detail:     []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	id := formatUUID(inc.ID)
	got := h.processAlert("fp-storm-unsuppress", "Alert-storm-unsuppress")
	if got != id {
		t.Fatalf("unsuppress attach incident = %s, want storm %s", got, id)
	}
	if h.incident(id).Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after unsuppressed storm attach", h.incident(id).Status)
	}
	if n := len(h.events(id, "unsuppressed")); n != 1 {
		t.Fatalf("unsuppressed events = %d, want 1", n)
	}
	if n := len(h.events(id, "escalation_started")); n != 1 {
		t.Fatalf("escalation_started events = %d, want 1 after unsuppressed storm attach", n)
	}
	if n := h.firstLevelNotifyCount(id); n != 1 {
		t.Fatalf("first-level notify count = %d, want 1 after unsuppressed storm attach", n)
	}
}

func TestDedupedAndAggregatedAttachDoNotRestartEscalation(t *testing.T) {
	h := newEngine(t)
	id := h.processAlert("fp-dedup", "HighError")
	cycleBefore := len(h.events(id, "escalation_started"))
	notifyBefore := h.firstLevelNotifyCount(id)
	if cycleBefore != 1 || notifyBefore != 1 {
		t.Fatalf("cycle=%d notify=%d, want 1/1 before attach", cycleBefore, notifyBefore)
	}

	if again := h.processAlert("fp-dedup", "HighError"); again != id {
		t.Fatalf("deduped incident = %s, want %s", again, id)
	}
	if got := len(h.events(id, "escalation_started")); got != cycleBefore {
		t.Fatalf("cycle = %d, want %d after deduped attach", got, cycleBefore)
	}
	if got := h.firstLevelNotifyCount(id); got != notifyBefore {
		t.Fatalf("first-level notify count = %d, want %d after deduped attach", got, notifyBefore)
	}

	if again := h.processAlert("fp-agg", "HighError"); again != id {
		t.Fatalf("aggregated incident = %s, want %s", again, id)
	}
	if got := len(h.events(id, "escalation_started")); got != cycleBefore {
		t.Fatalf("cycle = %d, want %d after aggregated attach", got, cycleBefore)
	}
	if got := h.firstLevelNotifyCount(id); got != notifyBefore {
		t.Fatalf("first-level notify count = %d, want %d after aggregated attach", got, notifyBefore)
	}
}

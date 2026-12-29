package jobs

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/store"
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

func newQueue(t *testing.T) *Queue {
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
	return New(db)
}

func TestClaimDueUsesSkipLocked(t *testing.T) {
	q := newQueue(t)
	if err := q.Enqueue(context.Background(), "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	jobs, err := q.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d", len(jobs))
	}
	again, err := q.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatal("claimed job should not be claimed twice")
	}
}

func TestEnqueueSameUniqueKeyDoesNotDuplicate(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	runAt := time.Now().Add(-time.Second)
	if err := q.Enqueue(ctx, "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, runAt); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, runAt); err != nil {
		t.Fatal(err)
	}
	jobs, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d, want 1 job for the same unique_key", len(jobs))
	}
}

func upsertJob(t *testing.T, q *Queue, kind, uniqueKey string, payload []byte, runAt time.Time) {
	t.Helper()
	if _, err := q.db.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values ($1, $2, $3, $4)
		on conflict (unique_key) do update
		set kind = excluded.kind,
		    payload = excluded.payload,
		    run_at = excluded.run_at,
		    locked_at = null,
		    attempts = 0,
		    last_error = null
	`, kind, payload, runAt.UTC(), uniqueKey); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteDeletesClaimedJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	if err := q.Complete(ctx, claimed[0].ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRow(ctx, `select count(*) from jobs where id = $1`, claimed[0].ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("jobs = %d, want 0 after Complete of claimed job", n)
	}
}

func TestCompleteDoesNotDeleteRescheduledSnoozeJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "snooze", "snooze:inc-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := time.Now().Add(15 * time.Minute).UTC()
	upsertJob(t, q, "snooze", "snooze:inc-1", []byte(`{"incident_id":"inc-1"}`), rescheduleAt)
	if err := q.Complete(ctx, claimed[0].ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRow(ctx, `select count(*) from jobs where unique_key = $1`, "snooze:inc-1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("snooze jobs = %d, want 1 after Complete of rescheduled job", n)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at from jobs where unique_key = $1
	`, "snooze:inc-1").Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("rescheduled snooze job should stay unlocked")
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want %s", runAt.UTC(), rescheduleAt)
	}
}

func TestCompleteDoesNotDeleteRescheduledLiftSilenceJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "lift_silence", "lift_silence:sil-1", map[string]any{"silence_id": "sil-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := time.Now().Add(2 * time.Hour).UTC()
	upsertJob(t, q, "lift_silence", "lift_silence:sil-1", []byte(`{"silence_id":"sil-1"}`), rescheduleAt)
	if err := q.Complete(ctx, claimed[0].ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRow(ctx, `select count(*) from jobs where unique_key = $1`, "lift_silence:sil-1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("lift_silence jobs = %d, want 1 after Complete of rescheduled job", n)
	}
}

func TestFailRetriesClaimedJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	retryAt := time.Now().Add(5 * time.Second).UTC()
	if err := q.Fail(ctx, claimed[0].ID, "boom", retryAt); err != nil {
		t.Fatal(err)
	}
	var runAt time.Time
	var lockedAt *time.Time
	var lastError *string
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at, last_error from jobs where id = $1
	`, claimed[0].ID).Scan(&runAt, &lockedAt, &lastError); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("failed claimed job should be unlocked")
	}
	if lastError == nil || *lastError != "boom" {
		t.Fatalf("last_error = %v, want boom", lastError)
	}
	if runAt.UTC().Sub(retryAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want retry at %s", runAt.UTC(), retryAt)
	}
}

func TestFailDoesNotOverwriteRescheduledSnoozeJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "snooze", "snooze:inc-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := time.Now().Add(15 * time.Minute).UTC()
	upsertJob(t, q, "snooze", "snooze:inc-1", []byte(`{"incident_id":"inc-1"}`), rescheduleAt)
	if err := q.Fail(ctx, claimed[0].ID, "handler failed", time.Now().Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRow(ctx, `select count(*) from jobs where unique_key = $1`, "snooze:inc-1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("snooze jobs = %d, want 1 after Fail of rescheduled job", n)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at from jobs where unique_key = $1
	`, "snooze:inc-1").Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("rescheduled snooze job should stay unlocked")
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want rescheduled %s (Fail must not pull it forward)", runAt.UTC(), rescheduleAt)
	}
}

func TestFailDoesNotOverwriteRescheduledLiftSilenceJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "lift_silence", "lift_silence:sil-1", map[string]any{"silence_id": "sil-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := time.Now().Add(2 * time.Hour).UTC()
	upsertJob(t, q, "lift_silence", "lift_silence:sil-1", []byte(`{"silence_id":"sil-1"}`), rescheduleAt)
	if err := q.Fail(ctx, claimed[0].ID, "handler failed", time.Now().Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRow(ctx, `select count(*) from jobs where unique_key = $1`, "lift_silence:sil-1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("lift_silence jobs = %d, want 1 after Fail of rescheduled job", n)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at from jobs where unique_key = $1
	`, "lift_silence:sil-1").Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("rescheduled lift_silence job should stay unlocked")
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want rescheduled %s (Fail must not pull it forward)", runAt.UTC(), rescheduleAt)
	}
}

func TestRescheduleUnlocksClaimedJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "snooze", "snooze:inc-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	runAt := time.Now().Add(15 * time.Minute).UTC()
	if err := q.Reschedule(ctx, claimed[0].ID, runAt); err != nil {
		t.Fatal(err)
	}
	var gotRunAt time.Time
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at from jobs where id = $1
	`, claimed[0].ID).Scan(&gotRunAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("rescheduled claimed job should be unlocked")
	}
	if gotRunAt.UTC().Sub(runAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want %s", gotRunAt.UTC(), runAt)
	}
}

func TestRescheduleDoesNotOverwriteUnlockedJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "snooze", "snooze:inc-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := time.Now().Add(15 * time.Minute).UTC()
	upsertJob(t, q, "snooze", "snooze:inc-1", []byte(`{"incident_id":"inc-1"}`), rescheduleAt)
	if err := q.Reschedule(ctx, claimed[0].ID, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at from jobs where unique_key = $1
	`, "snooze:inc-1").Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("upserted snooze job should stay unlocked")
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want upserted %s (Reschedule must not overwrite unlocked job)", runAt.UTC(), rescheduleAt)
	}
}

func TestUnlockClaimedJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	if err := q.Unlock(ctx, claimed[0].ID); err != nil {
		t.Fatal(err)
	}
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `select locked_at from jobs where id = $1`, claimed[0].ID).Scan(&lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("Unlock should clear locked_at on a claimed job")
	}
	again, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 1 {
		t.Fatalf("claimed %d, want 1 after Unlock so the due job can retry", len(again))
	}
}

func TestUnlockDoesNotOverwriteRescheduledSnoozeJob(t *testing.T) {
	q := newQueue(t)
	ctx := context.Background()
	if err := q.Enqueue(ctx, "snooze", "snooze:inc-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	rescheduleAt := time.Now().Add(15 * time.Minute).UTC()
	upsertJob(t, q, "snooze", "snooze:inc-1", []byte(`{"incident_id":"inc-1"}`), rescheduleAt)
	if err := q.Unlock(ctx, claimed[0].ID); err != nil {
		t.Fatal(err)
	}
	var runAt time.Time
	var lockedAt *time.Time
	if err := q.db.QueryRow(ctx, `
		select run_at, locked_at from jobs where unique_key = $1
	`, "snooze:inc-1").Scan(&runAt, &lockedAt); err != nil {
		t.Fatal(err)
	}
	if lockedAt != nil {
		t.Fatal("rescheduled snooze job should stay unlocked")
	}
	if runAt.UTC().Sub(rescheduleAt).Abs() > time.Second {
		t.Fatalf("run_at = %s, want rescheduled %s (Unlock must not overwrite)", runAt.UTC(), rescheduleAt)
	}
}

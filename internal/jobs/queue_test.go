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
			notification_deliveries, jobs, silences, incident_events, incident_alerts,
			incidents, alerts, schedule_overrides, schedules, notification_channels,
			integrations, services, escalation_steps, escalation_policies,
			team_members, teams, sessions, users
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

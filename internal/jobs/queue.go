package jobs

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store"
)

type Job struct {
	ID        string
	Kind      string
	Payload   json.RawMessage
	RunAt     time.Time
	LockedAt  *time.Time
	Attempts  int
	LastError string
	UniqueKey string
}

type Queue struct {
	db *store.DB
}

func New(db *store.DB) *Queue {
	return &Queue{db: db}
}

func (q *Queue) Enqueue(ctx context.Context, kind, uniqueKey string, payload any, runAt time.Time) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var key any
	if uniqueKey != "" {
		key = uniqueKey
	}
	_, err = q.db.Exec(ctx, `
		insert into jobs (kind, payload, run_at, unique_key)
		values ($1, $2, $3, $4)
		on conflict (unique_key) do nothing
	`, kind, raw, runAt.UTC(), key)
	return err
}

func (q *Queue) ClaimDue(ctx context.Context, limit int) ([]Job, error) {
	rows, err := q.db.Query(ctx, `
		update jobs
		set locked_at = now(), attempts = attempts + 1
		where id in (
		  select id from jobs
		  where locked_at is null and run_at <= now() and kind <> 'notify'
		  order by run_at
		  for update skip locked
		  limit $1
		)
		returning id, kind, payload, run_at, locked_at, attempts, last_error, unique_key, created_at
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

func (q *Queue) Complete(ctx context.Context, id string) error {
	_, err := q.db.Exec(ctx, `delete from jobs where id = $1 and locked_at is not null`, id)
	return err
}

func (q *Queue) Fail(ctx context.Context, id, lastError string, retryAt time.Time) error {
	_, err := q.db.Exec(ctx, `
		update jobs
		set locked_at = null,
		    last_error = $2,
		    run_at = $3
		where id = $1 and locked_at is not null
	`, id, lastError, retryAt.UTC())
	return err
}

func (q *Queue) Unlock(ctx context.Context, id string) error {
	_, err := q.db.Exec(ctx, `update jobs set locked_at = null where id = $1 and locked_at is not null`, id)
	return err
}

func (q *Queue) Reschedule(ctx context.Context, id string, runAt time.Time) error {
	_, err := q.db.Exec(ctx, `
		update jobs
		set locked_at = null,
		    run_at = $2
		where id = $1 and locked_at is not null
	`, id, runAt.UTC())
	return err
}

func (q *Queue) UnlockLocked(ctx context.Context) error {
	_, err := q.db.Exec(ctx, `update jobs set locked_at = null where locked_at is not null`)
	return err
}

type jobScanner interface {
	Scan(dest ...any) error
}

func scanJob(row jobScanner) (Job, error) {
	var (
		id        pgtype.UUID
		kind      string
		payload   []byte
		runAt     pgtype.Timestamptz
		lockedAt  pgtype.Timestamptz
		attempts  int32
		lastError pgtype.Text
		uniqueKey pgtype.Text
		createdAt pgtype.Timestamptz
	)
	if err := row.Scan(&id, &kind, &payload, &runAt, &lockedAt, &attempts, &lastError, &uniqueKey, &createdAt); err != nil {
		return Job{}, err
	}
	job := Job{
		ID:       formatUUID(id),
		Kind:     kind,
		Payload:  json.RawMessage(payload),
		RunAt:    runAt.Time,
		Attempts: int(attempts),
	}
	if lockedAt.Valid {
		t := lockedAt.Time
		job.LockedAt = &t
	}
	if lastError.Valid {
		job.LastError = lastError.String
	}
	if uniqueKey.Valid {
		job.UniqueKey = uniqueKey.String
	}
	if len(job.Payload) == 0 {
		job.Payload = json.RawMessage(`{}`)
	}
	return job, nil
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return sprintfUUID(b)
}

func sprintfUUID(b [16]byte) string {
	const hexdigits = "0123456789abcdef"
	buf := make([]byte, 36)
	hex := func(dst []byte, src []byte) {
		for i, v := range src {
			dst[i*2] = hexdigits[v>>4]
			dst[i*2+1] = hexdigits[v&0x0f]
		}
	}
	hex(buf[0:8], b[0:4])
	buf[8] = '-'
	hex(buf[9:13], b[4:6])
	buf[13] = '-'
	hex(buf[14:18], b[6:8])
	buf[18] = '-'
	hex(buf[19:23], b[8:10])
	buf[23] = '-'
	hex(buf[24:36], b[10:16])
	return string(buf)
}

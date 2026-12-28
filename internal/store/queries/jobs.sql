-- name: CreateJob :one
insert into jobs (kind, payload, run_at, unique_key)
values ($1, $2, $3, $4)
returning *;

-- name: UpsertJob :one
insert into jobs (kind, payload, run_at, unique_key)
values ($1, $2, $3, $4)
on conflict (unique_key) do update
set kind = excluded.kind,
    payload = excluded.payload,
    run_at = excluded.run_at,
    locked_at = null,
    attempts = 0,
    last_error = null
returning *;

-- name: DeleteUnlockedJobsByIncidentID :exec
delete from jobs
where payload->>'incident_id' = sqlc.arg(incident_id)::text
  and locked_at is null
  and kind in ('escalate', 'snooze', 'ack_timeout', 'ack_escalate');

-- name: CreateMonitor :one
insert into monitors (
  name, type, enabled, spec, service_id, severity,
  interval_seconds, timeout_seconds, fail_threshold, recover_threshold, heartbeat_token_hash
) values (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
)
returning *;

-- name: GetMonitor :one
select * from monitors where id = $1 and deleted_at is null;

-- name: GetMonitorByHeartbeatHash :one
select * from monitors
where heartbeat_token_hash = $1 and deleted_at is null and type = 'heartbeat';

-- name: ListMonitors :many
select * from monitors
where deleted_at is null
order by name
limit $1 offset $2;

-- name: CountMonitors :one
select count(*) from monitors where deleted_at is null;

-- name: ListEnabledMonitors :many
select * from monitors
where deleted_at is null and enabled = true
order by name;

-- name: UpdateMonitor :one
update monitors
set name = $2,
    type = $3,
    enabled = $4,
    spec = $5,
    service_id = $6,
    severity = $7,
    interval_seconds = $8,
    timeout_seconds = $9,
    fail_threshold = $10,
    recover_threshold = $11,
    updated_at = now()
where id = $1 and deleted_at is null
returning *;

-- name: SetMonitorEnabled :one
update monitors
set enabled = $2, updated_at = now()
where id = $1 and deleted_at is null
returning *;

-- name: SoftDeleteMonitor :exec
update monitors
set deleted_at = now(), enabled = false, updated_at = now()
where id = $1 and deleted_at is null;

-- name: UpdateMonitorRuntime :exec
update monitors
set last_status = $2,
    last_latency_ms = $3,
    last_checked_at = $4,
    updated_at = now()
where id = $1;

-- name: ReplaceMonitorProbes :exec
delete from monitor_probes where monitor_id = $1;

-- name: AddMonitorProbe :exec
insert into monitor_probes (monitor_id, probe_id) values ($1, $2)
on conflict do nothing;

-- name: ListMonitorProbeIDs :many
select probe_id from monitor_probes where monitor_id = $1;

-- name: ListProbeMonitors :many
select m.*
from monitors m
join monitor_probes mp on mp.monitor_id = m.id
where mp.probe_id = $1
  and m.deleted_at is null
  and m.enabled = true
  and m.type <> 'heartbeat';

-- name: InsertMonitorResult :one
insert into monitor_results (monitor_id, probe_id, ok, latency_ms, error, detail, checked_at)
values ($1, $2, $3, $4, $5, $6, $7)
on conflict (monitor_id, probe_id, checked_at) do update
set ok = excluded.ok
returning *;

-- name: ListMonitorResults :many
select * from monitor_results
where monitor_id = $1
order by checked_at desc
limit $2 offset $3;

-- name: CountMonitorResults :one
select count(*) from monitor_results where monitor_id = $1;

-- name: ListRecentMonitorResults :many
select * from monitor_results
where monitor_id = $1
order by checked_at desc
limit $2;

-- name: ListMonitorResultsSince :many
select * from monitor_results
where monitor_id = $1
  and checked_at >= $2
order by checked_at desc;

-- name: DeleteOldMonitorResults :exec
delete from monitor_results where checked_at < $1;

-- name: GetMonitorProbeState :one
select * from monitor_probe_states where monitor_id = $1 and probe_id = $2;

-- name: UpsertMonitorProbeState :exec
insert into monitor_probe_states (
  monitor_id, probe_id, consecutive_fail, consecutive_success, failed,
  last_ok, last_latency_ms, last_error, last_checked_at
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
on conflict (monitor_id, probe_id) do update
set consecutive_fail = excluded.consecutive_fail,
    consecutive_success = excluded.consecutive_success,
    failed = excluded.failed,
    last_ok = excluded.last_ok,
    last_latency_ms = excluded.last_latency_ms,
    last_error = excluded.last_error,
    last_checked_at = excluded.last_checked_at;

-- name: ListMonitorProbeStates :many
select * from monitor_probe_states where monitor_id = $1;

-- name: ResetMonitorProbeStates :exec
update monitor_probe_states
set consecutive_fail = 0, consecutive_success = 0, failed = false
where monitor_id = $1;

-- name: GetMonitorState :one
select * from monitor_states where monitor_id = $1;

-- name: UpsertMonitorState :exec
insert into monitor_states (
  monitor_id, consecutive_fail, consecutive_success, firing, firing_kind,
  last_heartbeat_at, last_eval_at, cert_alert_days, cert_expires_at
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
on conflict (monitor_id) do update
set consecutive_fail = excluded.consecutive_fail,
    consecutive_success = excluded.consecutive_success,
    firing = excluded.firing,
    firing_kind = excluded.firing_kind,
    last_heartbeat_at = excluded.last_heartbeat_at,
    last_eval_at = excluded.last_eval_at,
    cert_alert_days = excluded.cert_alert_days,
    cert_expires_at = excluded.cert_expires_at;

-- name: InsertHeartbeat :exec
insert into heartbeats (monitor_id, received_at) values ($1, $2);

-- name: LatestHeartbeat :one
select * from heartbeats where monitor_id = $1 order by received_at desc limit 1;

-- name: ListRecentHeartbeats :many
select * from heartbeats
where monitor_id = $1
order by received_at desc
limit $2;

-- name: ListHeartbeatsSince :many
select * from heartbeats
where monitor_id = $1
  and received_at >= $2
order by received_at desc;

-- name: CreateProbeTestRequest :one
insert into probe_test_requests (probe_id, monitor_id, monitor_type, spec, timeout_seconds)
values ($1, $2, $3, $4, $5)
returning *;

-- name: ListPendingProbeTests :many
select * from probe_test_requests
where probe_id = $1 and status = 'pending'
order by created_at;

-- name: FinishProbeTest :one
update probe_test_requests
set status = 'done', result = $2, finished_at = now()
where id = $1
returning *;

-- name: GetProbeTestRequest :one
select * from probe_test_requests where id = $1;

-- name: CreateStatusPage :one
insert into status_pages (name, slug, public) values ($1, $2, $3) returning *;

-- name: GetStatusPage :one
select * from status_pages where id = $1;

-- name: GetStatusPageBySlug :one
select * from status_pages where slug = $1;

-- name: ListStatusPages :many
select * from status_pages order by name limit $1 offset $2;

-- name: CountStatusPages :one
select count(*) from status_pages;

-- name: UpdateStatusPage :one
update status_pages
set name = $2, public = $3, updated_at = now()
where id = $1
returning *;

-- name: DeleteStatusPage :exec
delete from status_pages where id = $1;

-- name: ReplaceStatusPageMonitors :exec
delete from status_page_monitors where status_page_id = $1;

-- name: AddStatusPageMonitor :exec
insert into status_page_monitors (status_page_id, monitor_id) values ($1, $2)
on conflict do nothing;

-- name: ListStatusPageMonitorIDs :many
select monitor_id from status_page_monitors where status_page_id = $1;

-- name: GetIntegrationByName :one
select * from integrations where name = $1;

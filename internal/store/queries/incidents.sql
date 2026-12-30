-- name: CreateIncident :one
insert into incidents (
  service_id, fingerprint, alert_name, title, severity, status,
  occurrence_count, created_at, updated_at
) values (
  $1, $2, $3, $4, $5, $6, $7, $8, $9
)
returning *;

-- name: GetIncident :one
select * from incidents where id = $1;

-- name: GetIncidentIDByAlertID :one
select incident_id from incident_alerts where alert_id = $1;

-- name: AttachAlertToIncident :exec
insert into incident_alerts (incident_id, alert_id)
values ($1, $2)
on conflict do nothing;

-- name: GetOpenIncidentByFingerprint :one
select i.*
from incidents i
join incident_alerts ia on ia.incident_id = i.id
join alerts a on a.id = ia.alert_id
where i.service_id = $1
  and a.fingerprint = $2
  and i.status <> 'Resolved'
order by i.created_at desc, i.id desc
limit 1;

-- name: ListSuppressedIncidents :many
select * from incidents
where status = 'Suppressed'
order by created_at, id;

-- name: ListOpenIncidents :many
select * from incidents
where status <> 'Resolved'
order by created_at, id;

-- name: GetIncidentByFingerprint :one
select * from incidents
where fingerprint = $1
order by created_at desc, id desc
limit 1;

-- name: GetOpenIncidentByAlertName :one
select * from incidents
where service_id = $1
  and alert_name = $2
  and status <> 'Resolved'
  and created_at >= $3
order by created_at desc, id desc
limit 1;

-- name: CountRecentIncidentsByService :one
select count(*) from incidents
where service_id = $1
  and created_at >= $2
  and title <> '告警风暴';

-- name: GetOpenStormIncident :one
select * from incidents
where service_id = $1
  and title = '告警风暴'
  and status <> 'Resolved'
order by created_at desc, id desc
limit 1;

-- name: GetRecentlyResolvedIncidentByFingerprint :one
select i.*
from incidents i
join incident_alerts ia on ia.incident_id = i.id
join alerts a on a.id = ia.alert_id
where i.service_id = $1
  and a.fingerprint = $2
  and i.status = 'Resolved'
  and i.resolved_at >= $3
order by i.resolved_at desc, i.id desc
limit 1;

-- name: GetLatestIncidentByFingerprint :one
select i.*
from incidents i
join incident_alerts ia on ia.incident_id = i.id
join alerts a on a.id = ia.alert_id
where a.service_id = $1
  and a.fingerprint = $2
order by i.updated_at desc, i.id desc
limit 1;

-- name: ListAlertsByIncident :many
select a.*
from alerts a
join incident_alerts ia on ia.alert_id = a.id
where ia.incident_id = $1;

-- name: TouchIncidentOccurrence :one
update incidents
set occurrence_count = occurrence_count + 1,
    title = $2,
    severity = $3,
    updated_at = $4,
    version = version + 1
where id = $1
returning *;

-- name: SuppressIncident :one
update incidents
set status = 'Suppressed',
    title = $2,
    severity = $3,
    updated_at = $4,
    version = version + 1
where id = $1
  and status = 'Triggered'
returning *;

-- name: AutoResolveIncident :one
update incidents
set status = 'Resolved',
    resolved_at = $2,
    resolve_reason = 'auto_resolved',
    updated_at = $2,
    version = version + 1
where id = $1
returning *;

-- name: MarkIncidentMonitorRecovered :one
update incidents
set monitor_recovered = true,
    updated_at = $2,
    version = version + 1
where id = $1
returning *;

-- name: LiftSuppressedIncident :one
update incidents
set status = 'Triggered',
    updated_at = $2,
    version = version + 1
where id = $1
  and status = 'Suppressed'
returning *;

-- name: ReopenIncident :one
update incidents
set status = 'Triggered',
    assignee_id = null,
    acknowledged_at = null,
    snoozed_until = null,
    resolved_at = null,
    resolve_reason = null,
    monitor_recovered = false,
    occurrence_count = occurrence_count + 1,
    title = $2,
    severity = $3,
    updated_at = $4,
    version = version + 1
where id = $1
returning *;

-- name: CreateIncidentEvent :one
insert into incident_events (incident_id, actor_id, source, action, detail)
values ($1, $2, $3, $4, $5)
returning *;

-- name: ListIncidentEvents :many
select * from incident_events
where incident_id = $1
order by created_at, id;

-- name: ListIncidents :many
select * from incidents
where (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
  and (sqlc.narg(severity)::text is null or severity = sqlc.narg(severity))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(assignee_id)::uuid is null or assignee_id = sqlc.narg(assignee_id))
  and (sqlc.narg(assignee_ids)::uuid[] is null or assignee_id = any(sqlc.narg(assignee_ids)::uuid[]))
  and (sqlc.narg(q)::text is null or title ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from))
  and (sqlc.narg(created_to)::timestamptz is null or created_at <= sqlc.narg(created_to))
order by updated_at desc, id desc
limit sqlc.arg(limit_count) offset sqlc.arg(offset_count);

-- name: CountIncidents :one
select count(*) from incidents
where (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
  and (sqlc.narg(severity)::text is null or severity = sqlc.narg(severity))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(assignee_id)::uuid is null or assignee_id = sqlc.narg(assignee_id))
  and (sqlc.narg(assignee_ids)::uuid[] is null or assignee_id = any(sqlc.narg(assignee_ids)::uuid[]))
  and (sqlc.narg(q)::text is null or title ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from))
  and (sqlc.narg(created_to)::timestamptz is null or created_at <= sqlc.narg(created_to));

-- name: UpdateIncidentLocked :one
update incidents
set status = $3,
    assignee_id = $4,
    acknowledged_at = $5,
    resolved_at = $6,
    snoozed_until = $7,
    resolve_reason = $8,
    updated_at = $9,
    version = version + 1
where id = $1
  and version = $2
returning *;

-- name: LockService :one
select * from services where id = $1 for update;

-- name: CountStatsAlerts :one
select count(*) from alerts
where starts_at >= sqlc.arg(from_time)
  and starts_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: CountStatsIncidents :one
select count(*) from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: AvgStatsMTTASeconds :one
-- MTTA is create-to-first-ack. Currently unacked incidents are excluded.
-- Duration uses the first action=ack event, not the latest acknowledged_at
-- (unack clears acknowledged_at; a later ack writes a new time).
select coalesce(avg(extract(epoch from (first_ack_at - created_at))), 0)::float8
from (
  select
    i.created_at,
    coalesce(
      (
        select e.created_at
        from incident_events e
        where e.incident_id = i.id
          and e.action = 'ack'
        order by e.created_at, e.id
        limit 1
      ),
      i.acknowledged_at
    ) as first_ack_at
  from incidents i
  where i.created_at >= sqlc.arg(from_time)
    and i.created_at < sqlc.arg(to_time)
    and i.acknowledged_at is not null
    and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
) acked
where first_ack_at is not null;

-- name: AvgStatsMTTRSeconds :one
select coalesce(avg(extract(epoch from (resolved_at - created_at))), 0)::float8
from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and status = 'Resolved'
  and resolved_at is not null
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: CountStatsAckedIncidents :one
select count(*) from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and acknowledged_at is not null
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: CountStatsEscalatedIncidents :one
select count(*) from incidents i
where i.created_at >= sqlc.arg(from_time)
  and i.created_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
  and (
    exists (
      select 1 from incident_events e
      where e.incident_id = i.id
        and e.action = 'notified'
        and e.detail->>'reason' in ('escalate', 'ack_escalate')
    )
    or exists (
      select 1 from incident_events e
      where e.incident_id = i.id
        and e.action = 'notified'
        and coalesce((e.detail->>'step')::int, 1) > 1
    )
  );

-- name: CountStatsResolvedIncidents :one
select count(*) from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and status = 'Resolved'
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: CountStatsAutoResolvedIncidents :one
select count(*) from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and status = 'Resolved'
  and resolve_reason = 'auto_resolved'
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: ListStatsTopFingerprints :many
select fingerprint, count(*)::bigint as count
from alerts
where starts_at >= sqlc.arg(from_time)
  and starts_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by fingerprint
order by count(*) desc, fingerprint
limit 10;

-- name: ListStatsUserAcks :many
select
  ack_user_id as user_id,
  count(*)::bigint as ack_count,
  coalesce(
    avg(extract(epoch from (resolved_at - acknowledged_at)))
      filter (where status = 'Resolved' and resolved_at is not null and acknowledged_at is not null),
    0
  )::float8 as avg_handle_seconds
from (
  select
    i.status,
    i.acknowledged_at,
    i.resolved_at,
    coalesce(
      (
        select e.actor_id
        from incident_events e
        where e.incident_id = i.id
          and e.action = 'ack'
          and e.actor_id is not null
        order by e.created_at, e.id
        limit 1
      ),
      i.assignee_id
    ) as ack_user_id
  from incidents i
  where i.created_at >= sqlc.arg(from_time)
    and i.created_at < sqlc.arg(to_time)
    and i.acknowledged_at is not null
    and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
) acked
where ack_user_id is not null
group by ack_user_id
order by ack_count desc, ack_user_id;

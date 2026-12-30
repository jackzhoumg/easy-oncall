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
  acked.ack_user_id as user_id,
  u.display_name,
  count(*)::bigint as ack_count,
  coalesce(
    avg(extract(epoch from (acked.resolved_at - acked.first_ack_at)))
      filter (where acked.status = 'Resolved' and acked.resolved_at is not null and acked.first_ack_at is not null),
    0
  )::float8 as avg_handle_seconds,
  count(*) filter (
    where extract(dow from timezone('Asia/Shanghai', acked.first_ack_at)) in (0, 6)
      or extract(hour from timezone('Asia/Shanghai', acked.first_ack_at)) >= 22
      or extract(hour from timezone('Asia/Shanghai', acked.first_ack_at)) < 8
  )::bigint as off_hours_ack_count
from (
  select
    i.status,
    i.acknowledged_at,
    i.resolved_at,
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
    ) as first_ack_at,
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
join users u on u.id = acked.ack_user_id
where acked.ack_user_id is not null
group by acked.ack_user_id, u.display_name
order by ack_count desc, acked.ack_user_id;

-- name: CountStatsNoiseIncidents :one
-- 自动恢复，或未认领就被关闭，都算无效打扰。
select count(*) from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and (
    resolve_reason = 'auto_resolved'
    or (status = 'Resolved' and acknowledged_at is null)
  )
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: CountStatsOffHoursIncidents :one
-- 夜间 22:00-08:00 或周末，按 Asia/Shanghai 计。
select count(*) from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and (
    extract(dow from timezone('Asia/Shanghai', created_at)) in (0, 6)
    or extract(hour from timezone('Asia/Shanghai', created_at)) >= 22
    or extract(hour from timezone('Asia/Shanghai', created_at)) < 8
  )
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: AvgStatsHumanMTTASeconds :one
-- 只统计人工认领的故障。自动恢复且无人介入的不计入。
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
    and coalesce(i.resolve_reason, '') <> 'auto_resolved'
    and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
) acked
where first_ack_at is not null;

-- name: AvgStatsHumanMTTRSeconds :one
-- 只统计人工认领后关闭的故障，排除自动恢复噪音。
select coalesce(avg(extract(epoch from (resolved_at - created_at))), 0)::float8
from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and status = 'Resolved'
  and resolved_at is not null
  and acknowledged_at is not null
  and coalesce(resolve_reason, '') <> 'auto_resolved'
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id));

-- name: ListStatsTopGovernance :many
with alert_counts as (
  select
    a.fingerprint,
    a.service_id,
    count(*)::bigint as alert_count,
    (array_agg(a.title order by a.starts_at desc, a.id desc))[1] as alert_title
  from alerts a
  where a.starts_at >= sqlc.arg(from_time)
    and a.starts_at < sqlc.arg(to_time)
    and (sqlc.narg(service_id)::uuid is null or a.service_id = sqlc.narg(service_id))
  group by a.fingerprint, a.service_id
),
incident_stats as (
  select
    i.fingerprint,
    i.service_id,
    count(*)::bigint as incident_count,
    count(*) filter (
      where i.status = 'Resolved' and coalesce(i.resolve_reason, '') = 'auto_resolved'
    )::bigint as auto_resolved,
    count(*) filter (where i.status = 'Resolved')::bigint as resolved,
    coalesce(
      avg(extract(epoch from (i.resolved_at - i.created_at)))
        filter (where i.status = 'Resolved' and i.resolved_at is not null),
      0
    )::float8 as avg_resolve_seconds,
    (array_agg(i.title order by i.created_at desc, i.id desc))[1] as incident_title,
    (array_agg(i.id order by i.created_at desc, i.id desc))[1] as sample_incident_id
  from incidents i
  where i.created_at >= sqlc.arg(from_time)
    and i.created_at < sqlc.arg(to_time)
    and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
  group by i.fingerprint, i.service_id
),
merged as (
  select
    coalesce(a.fingerprint, i.fingerprint)::text as fingerprint,
    coalesce(a.service_id, i.service_id) as service_id,
    coalesce(a.alert_count, i.incident_count, 0)::bigint as count,
    coalesce(nullif(i.incident_title, ''), nullif(a.alert_title, ''), coalesce(a.fingerprint, i.fingerprint))::text as title,
    coalesce(i.auto_resolved, 0)::bigint as auto_resolved,
    coalesce(i.resolved, 0)::bigint as resolved,
    coalesce(i.avg_resolve_seconds, 0)::float8 as avg_resolve_seconds,
    i.sample_incident_id
  from alert_counts a
  full outer join incident_stats i
    on a.fingerprint = i.fingerprint
   and a.service_id = i.service_id
)
select
  m.fingerprint,
  m.service_id,
  s.name as service_name,
  m.title,
  m.count,
  m.auto_resolved,
  m.resolved,
  m.avg_resolve_seconds,
  m.sample_incident_id::uuid as sample_incident_id
from merged m
join services s on s.id = m.service_id
order by m.count desc, m.fingerprint
limit 10;

-- name: ListStatsHourlyAlerts :many
select
  extract(hour from timezone('Asia/Shanghai', starts_at))::int as hour,
  count(*)::bigint as count
from alerts
where starts_at >= sqlc.arg(from_time)
  and starts_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by 1
order by 1;

-- name: ListStatsUserResolves :many
select
  resolved.resolve_user_id as user_id,
  u.display_name,
  count(*)::bigint as resolve_count
from (
  select
    (
      select e.actor_id
      from incident_events e
      where e.incident_id = i.id
        and e.action = 'resolve'
        and e.actor_id is not null
      order by e.created_at, e.id
      limit 1
    ) as resolve_user_id
  from incidents i
  where i.created_at >= sqlc.arg(from_time)
    and i.created_at < sqlc.arg(to_time)
    and i.status = 'Resolved'
    and coalesce(i.resolve_reason, '') <> 'auto_resolved'
    and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
) resolved
join users u on u.id = resolved.resolve_user_id
where resolved.resolve_user_id is not null
group by resolved.resolve_user_id, u.display_name
order by resolve_count desc, resolved.resolve_user_id;

-- name: ListStatsDailyAlertTrend :many
select
  to_char((timezone('Asia/Shanghai', starts_at))::date, 'YYYY-MM-DD')::text as bucket,
  count(*)::bigint as count
from alerts
where starts_at >= sqlc.arg(from_time)
  and starts_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by 1
order by 1;

-- name: ListStatsHourlyAlertTrend :many
select
  to_char(date_trunc('hour', timezone('Asia/Shanghai', starts_at)), 'YYYY-MM-DD"T"HH24:00')::text as bucket,
  count(*)::bigint as count
from alerts
where starts_at >= sqlc.arg(from_time)
  and starts_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by 1
order by 1;

-- name: ListStatsDailyHumanIncidentTrend :many
select
  to_char((timezone('Asia/Shanghai', created_at))::date, 'YYYY-MM-DD')::text as bucket,
  count(*)::bigint as count
from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and coalesce(resolve_reason, '') <> 'auto_resolved'
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by 1
order by 1;

-- name: ListStatsHourlyHumanIncidentTrend :many
select
  to_char(date_trunc('hour', timezone('Asia/Shanghai', created_at)), 'YYYY-MM-DD"T"HH24:00')::text as bucket,
  count(*)::bigint as count
from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and coalesce(resolve_reason, '') <> 'auto_resolved'
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by 1
order by 1;

-- name: ListStatsAlertTitleCounts :many
with alert_counts as (
  select
    a.fingerprint,
    a.service_id,
    count(*)::bigint as alert_count,
    (array_agg(a.title order by a.starts_at desc, a.id desc))[1] as alert_title
  from alerts a
  where a.starts_at >= sqlc.arg(from_time)
    and a.starts_at < sqlc.arg(to_time)
    and (sqlc.narg(service_id)::uuid is null or a.service_id = sqlc.narg(service_id))
  group by a.fingerprint, a.service_id
),
incident_stats as (
  select
    i.fingerprint,
    i.service_id,
    count(*)::bigint as incident_count,
    (array_agg(i.title order by i.created_at desc, i.id desc))[1] as incident_title
  from incidents i
  where i.created_at >= sqlc.arg(from_time)
    and i.created_at < sqlc.arg(to_time)
    and (sqlc.narg(service_id)::uuid is null or i.service_id = sqlc.narg(service_id))
  group by i.fingerprint, i.service_id
)
select
  coalesce(a.fingerprint, i.fingerprint)::text as fingerprint,
  coalesce(a.service_id, i.service_id) as service_id,
  s.name as service_name,
  coalesce(nullif(i.incident_title, ''), nullif(a.alert_title, ''), coalesce(a.fingerprint, i.fingerprint))::text as title,
  coalesce(a.alert_count, i.incident_count, 0)::bigint as count
from alert_counts a
full outer join incident_stats i
  on a.fingerprint = i.fingerprint
 and a.service_id = i.service_id
join services s on s.id = coalesce(a.service_id, i.service_id)
order by count desc, coalesce(a.fingerprint, i.fingerprint);

-- name: ListStatsHourlyIncidents :many
select
  extract(hour from timezone('Asia/Shanghai', created_at))::int as hour,
  count(*)::bigint as count
from incidents
where created_at >= sqlc.arg(from_time)
  and created_at < sqlc.arg(to_time)
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
group by 1
order by 1;

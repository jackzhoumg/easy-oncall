-- name: CreateService :one
insert into services (name, escalation_policy_id, aggregate_window_seconds, ignore_labels)
values ($1, $2, $3, $4)
returning *;

-- name: GetService :one
select * from services where id = $1;

-- name: GetServiceByName :one
select * from services where name = $1;

-- name: ListServices :many
select * from services order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountServices :one
select count(*) from services;

-- name: UpdateService :one
update services
set name = $2,
    escalation_policy_id = $3,
    aggregate_window_seconds = $4,
    ignore_labels = $5,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteService :exec
delete from services where id = $1;

-- name: CountOpenIncidentsByService :one
select count(*) from incidents where service_id = $1 and status <> 'Resolved';

-- name: CountIncidentsByService :one
select count(*) from incidents where service_id = $1;

-- name: CountAlertsByService :one
select count(*) from alerts where service_id = $1;

-- name: CountEnabledIntegrationsByService :one
select count(*) from integrations where default_service_id = $1 and enabled = true;

-- name: CountIntegrationsByService :one
select count(*) from integrations where default_service_id = $1;

-- name: CountSilencesByService :one
select count(*) from silences where service_id = $1;

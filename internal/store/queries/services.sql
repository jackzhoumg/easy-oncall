-- name: CreateService :one
insert into services (name, escalation_policy_id, aggregate_window_seconds, ignore_labels)
values ($1, $2, $3, $4)
returning *;

-- name: GetService :one
select * from services where id = $1;

-- name: GetServiceByName :one
select * from services where name = $1;

-- name: ListServices :many
select * from services order by created_at;

-- name: UpdateService :one
update services
set name = $2,
    escalation_policy_id = $3,
    aggregate_window_seconds = $4,
    ignore_labels = $5
where id = $1
returning *;

-- name: DeleteService :exec
delete from services where id = $1;

-- name: CountOpenIncidentsByService :one
select count(*) from incidents where service_id = $1 and status <> 'Resolved';

-- name: CountEnabledIntegrationsByService :one
select count(*) from integrations where default_service_id = $1 and enabled = true;

-- name: ClearServiceIntegrationDefaults :exec
update integrations set default_service_id = null where default_service_id = $1;

-- name: ClearServiceSilences :exec
update silences set service_id = null where service_id = $1;

-- name: DeleteIncidentsByService :exec
delete from incidents where service_id = $1;

-- name: DeleteAlertsByService :exec
delete from alerts where service_id = $1;

-- name: CreateIntegration :one
insert into integrations (name, type, key_hash, key_suffix, default_service_id, enabled)
values ($1, $2, $3, $4, $5, $6)
returning *;

-- name: GetIntegration :one
select * from integrations where id = $1;

-- name: GetIntegrationByKeyHash :one
select * from integrations where key_hash = $1;

-- name: ListIntegrations :many
select * from integrations order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountIntegrations :one
select count(*) from integrations;

-- name: UpdateIntegration :one
update integrations
set name = $2,
    default_service_id = $3,
    enabled = $4,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteIntegration :exec
delete from integrations where id = $1;

-- name: CountAlertsByIntegration :one
select count(*) from alerts where integration_id = $1;

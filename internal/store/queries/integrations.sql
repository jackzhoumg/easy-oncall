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

-- name: UpdateIntegrationPipeline :one
update integrations
set name = $2,
    default_service_id = $3,
    enabled = $4,
    source = $5,
    no_event_after_seconds = $6,
    extra_labels = $7,
    field_mapping = $8,
    drop_matchers = $9,
    updated_at = now()
where id = $1
returning *;

-- name: TouchIntegrationEvent :one
update integrations
set last_event_at = $2,
    first_event_at = coalesce(first_event_at, $2),
    no_event_open = false,
    updated_at = now()
where id = $1
returning *;

-- name: SetIntegrationNoEventOpen :exec
update integrations
set no_event_open = $2,
    updated_at = now()
where id = $1;

-- name: ListWatchedIntegrations :many
select * from integrations
where enabled = true
  and no_event_after_seconds > 0
order by id;

-- name: CreateIntegrationRoute :one
insert into integration_routes (integration_id, priority, matchers, service_id)
values ($1, $2, $3, $4)
returning *;

-- name: ListIntegrationRoutes :many
select * from integration_routes
where integration_id = $1
order by priority, id;

-- name: DeleteIntegrationRoutes :exec
delete from integration_routes where integration_id = $1;

-- name: DeleteIntegration :exec
delete from integrations where id = $1;

-- name: CountAlertsByIntegration :one
select count(*) from alerts where integration_id = $1;

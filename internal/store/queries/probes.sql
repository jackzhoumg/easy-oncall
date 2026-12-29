-- name: CreateProbe :one
insert into probes (name, location, allow_private_targets, status)
values ($1, $2, $3, 'pending')
returning *;

-- name: GetProbe :one
select * from probes where id = $1;

-- name: GetProbeByName :one
select * from probes where name = $1;

-- name: ListProbes :many
select * from probes order by name limit $1 offset $2;

-- name: CountProbes :one
select count(*) from probes;

-- name: UpdateProbe :one
update probes
set name = $2,
    location = $3,
    allow_private_targets = $4,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteProbe :exec
delete from probes where id = $1;

-- name: MarkProbeHeartbeat :one
update probes
set last_heartbeat_at = $2,
    status = 'online',
    updated_at = now()
where id = $1
returning *;

-- name: MarkStaleProbesOffline :many
update probes
set status = 'offline',
    updated_at = now()
where status = 'online'
  and last_heartbeat_at is not null
  and last_heartbeat_at < $1
returning *;

-- name: ListOnlineProbes :many
select * from probes where status = 'online';

-- name: CountProbeMonitors :one
select count(*) from monitor_probes where probe_id = $1;

-- name: CreateProbeCredential :exec
insert into probe_credentials (probe_id, register_token_hash)
values ($1, $2);

-- name: GetProbeCredentialByRegisterHash :one
select * from probe_credentials where register_token_hash = $1;

-- name: GetProbeCredentialByHash :one
select * from probe_credentials where credential_hash = $1;

-- name: CompleteProbeRegistration :one
update probe_credentials
set credential_hash = $2,
    registered_at = now(),
    register_token_hash = $3
where probe_id = $1
  and registered_at is null
returning *;

-- name: GetProbeCredential :one
select * from probe_credentials where probe_id = $1;

-- name: RotateProbeRegisterToken :one
update probe_credentials
set register_token_hash = $2
where probe_id = $1
  and registered_at is null
returning *;

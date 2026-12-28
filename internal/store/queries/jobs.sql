-- name: CreateJob :one
insert into jobs (kind, payload, run_at, unique_key)
values ($1, $2, $3, $4)
returning *;

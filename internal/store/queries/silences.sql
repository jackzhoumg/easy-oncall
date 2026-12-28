-- name: CreateSilence :one
insert into silences (service_id, matchers, starts_at, ends_at, created_by, comment)
values ($1, $2, $3, $4, $5, $6)
returning *;

-- name: GetSilence :one
select * from silences where id = $1;

-- name: ListSilences :many
select * from silences
order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountSilences :one
select count(*) from silences;

-- name: UpdateSilence :one
update silences
set service_id = $2,
    matchers = $3,
    starts_at = $4,
    ends_at = $5,
    comment = $6,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteSilence :exec
delete from silences where id = $1;

-- name: ListActiveSilences :many
select * from silences
where starts_at <= $1
  and ends_at >= $1
order by created_at desc, id desc;

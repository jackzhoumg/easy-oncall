-- name: CreateAPIToken :one
insert into api_tokens (user_id, name, token_hash, token_suffix)
values ($1, $2, $3, $4)
returning *;

-- name: GetUserByAPITokenHash :one
select u.*
from api_tokens t
join users u on u.id = t.user_id
where t.token_hash = $1;

-- name: ListAPITokens :many
select * from api_tokens
where user_id = $1
order by created_at desc;

-- name: DeleteAPIToken :exec
delete from api_tokens
where id = $1 and user_id = $2;

-- name: CreateSession :one
insert into sessions (user_id, token_hash, expires_at)
values ($1, $2, $3)
returning *;

-- name: GetUserBySessionTokenHash :one
select u.*
from sessions s
join users u on u.id = s.user_id
where s.token_hash = $1 and s.expires_at > now();

-- name: DeleteSessionByTokenHash :exec
delete from sessions where token_hash = $1;

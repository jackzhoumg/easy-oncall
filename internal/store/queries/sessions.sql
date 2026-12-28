-- name: CreateSession :one
insert into sessions (user_id, token_hash, expires_at)
values ($1, $2, $3)
returning *;

-- name: GetUserBySessionTokenHash :one
select u.id, u.username, u.password_hash, u.display_name, u.role, u.wecom_userid, u.feishu_open_id, u.phone, u.created_at
from sessions s
join users u on u.id = s.user_id
where s.token_hash = $1 and s.expires_at > now();

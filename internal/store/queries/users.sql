-- name: GetUserByUsername :one
select * from users where username = $1;

-- name: CreateUser :one
insert into users (username, password_hash, display_name, role, wecom_userid, feishu_open_id, phone)
values ($1, $2, $3, $4, $5, $6, $7)
returning *;

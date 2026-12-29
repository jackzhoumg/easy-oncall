-- name: GetUserByUsername :one
select * from users where username = $1;

-- name: GetUserByEmail :one
select * from users where email = $1;

-- name: GetUserByPhone :one
select * from users where phone = $1;

-- name: UpdateUserEmail :exec
update users set email = $2, updated_at = now() where id = $1;

-- name: GetUserByID :one
select * from users where id = $1;

-- name: ListUsers :many
select * from users order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountUsers :one
select count(*) from users;

-- name: CountAdmins :one
select count(*) from users where role = 'admin';

-- name: GetFirstAdmin :one
select * from users where role = 'admin' order by created_at, id limit 1;

-- name: GetFirstAdminExcluding :one
select * from users where role = 'admin' and id <> $1 order by created_at, id limit 1;

-- name: ListAdminIDs :many
select id from users where role = 'admin' order by created_at, id;

-- name: CreateUser :one
insert into users (username, password_hash, display_name, role, wecom_userid, feishu_open_id, phone)
values ($1, $2, $3, $4, $5, $6, $7)
returning *;

-- name: UpdateUser :one
update users
set display_name = $2,
    role = $3,
    wecom_userid = $4,
    feishu_open_id = $5,
    phone = $6,
    updated_at = now()
where id = $1
returning *;

-- name: UpdateUserPassword :exec
update users set password_hash = $2, updated_at = now() where id = $1;

-- name: DeleteUserSessions :exec
delete from sessions where user_id = $1;

-- name: DeleteUserTeamMemberships :exec
delete from team_members where user_id = $1;

-- name: DeleteUser :exec
delete from users where id = $1;

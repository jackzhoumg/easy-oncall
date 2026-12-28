-- name: CreateTeam :one
insert into teams (name) values ($1) returning *;

-- name: GetTeam :one
select * from teams where id = $1;

-- name: ListTeams :many
select * from teams order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountTeams :one
select count(*) from teams;

-- name: UpdateTeam :one
update teams set name = $2, updated_at = now() where id = $1 returning *;

-- name: TouchTeam :exec
update teams set updated_at = now() where id = $1;

-- name: DeleteTeamMembers :exec
delete from team_members where team_id = $1;

-- name: DeleteTeam :exec
delete from teams where id = $1;

-- name: AddTeamMember :exec
insert into team_members (team_id, user_id) values ($1, $2);

-- name: ListTeamMemberIDs :many
select user_id from team_members where team_id = $1 order by user_id;

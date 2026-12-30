-- name: CreateTeam :one
insert into teams (name) values ($1) returning *;

-- name: GetTeam :one
select * from teams where id = $1;

-- name: GetTeamByName :one
select * from teams where name = $1;

-- name: ListTeamIDsByUser :many
select team_id from team_members where user_id = $1 order by team_id;

-- name: CountOIDCDefaultTeamRefs :one
select count(*) from oidc_settings where sqlc.arg(team_id)::uuid = any(default_team_ids);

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

-- name: ListUserIDsByTeamIDs :many
select distinct user_id from team_members
where team_id = any($1::uuid[])
order by user_id;

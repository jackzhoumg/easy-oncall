-- name: CreateTeam :one
insert into teams (name) values ($1) returning *;

-- name: GetTeam :one
select * from teams where id = $1;

-- name: ListTeams :many
select * from teams order by created_at;

-- name: UpdateTeam :one
update teams set name = $2 where id = $1 returning *;

-- name: DeleteTeamMembers :exec
delete from team_members where team_id = $1;

-- name: DeleteTeam :exec
delete from teams where id = $1;

-- name: AddTeamMember :exec
insert into team_members (team_id, user_id) values ($1, $2);

-- name: ListTeamMemberIDs :many
select user_id from team_members where team_id = $1 order by user_id;

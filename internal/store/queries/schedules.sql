-- name: CreateSchedule :one
insert into schedules (name, rotation, interval_hours, participants, starts_at)
values ($1, $2, $3, $4, $5)
returning *;

-- name: GetSchedule :one
select * from schedules where id = $1;

-- name: ListSchedules :many
select * from schedules order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountSchedules :one
select count(*) from schedules;

-- name: UpdateSchedule :one
update schedules
set name = $2,
    rotation = $3,
    interval_hours = $4,
    participants = $5,
    starts_at = $6,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteSchedule :exec
delete from schedules where id = $1;

-- name: CreateScheduleOverride :one
insert into schedule_overrides (schedule_id, user_id, starts_at, ends_at)
values ($1, $2, $3, $4)
returning *;

-- name: GetScheduleOverride :one
select * from schedule_overrides where id = $1 and schedule_id = $2;

-- name: ListScheduleOverrides :many
select * from schedule_overrides where schedule_id = $1 order by starts_at, id;

-- name: UpdateScheduleOverride :one
update schedule_overrides
set user_id = $3,
    starts_at = $4,
    ends_at = $5
where id = $1 and schedule_id = $2
returning *;

-- name: DeleteScheduleOverride :exec
delete from schedule_overrides where id = $1 and schedule_id = $2;

-- name: CountSchedulesByParticipant :one
select count(*) from schedules where $1::uuid = any(participants);

-- name: CountScheduleOverridesByUser :one
select count(*) from schedule_overrides where user_id = $1;

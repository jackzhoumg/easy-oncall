-- name: CreateSchedule :one
insert into schedules (name, rotation, interval_hours, participants, starts_at, weekday_mask, handoff_notify)
values ($1, $2, $3, $4, $5, $6, $7)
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
    weekday_mask = $7,
    handoff_notify = $8,
    updated_at = now()
where id = $1
returning *;

-- name: ListHandoffSchedules :many
select * from schedules
where handoff_notify = true
order by id;

-- name: MarkScheduleHandoffNotified :exec
update schedules
set last_handoff_notified_at = $2,
    updated_at = now()
where id = $1;

-- name: CreateScheduleLayer :one
insert into schedule_layers (
  schedule_id, name, rotation, interval_hours, participants, starts_at, start_hour, end_hour, weekday_mask
) values (
  $1, $2, $3, $4, $5, $6, $7, $8, $9
)
returning *;

-- name: ListScheduleLayers :many
select * from schedule_layers
where schedule_id = $1
order by start_hour, id;

-- name: DeleteScheduleLayers :exec
delete from schedule_layers where schedule_id = $1;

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

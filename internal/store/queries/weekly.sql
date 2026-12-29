-- name: UpsertWeeklyReport :one
insert into weekly_reports (week_start, week_end, payload)
values ($1, $2, $3)
on conflict (week_start) do update
set week_end = excluded.week_end,
    payload = excluded.payload,
    created_at = now()
returning *;

-- name: GetWeeklyReportByStart :one
select * from weekly_reports where week_start = $1;

-- name: ListWeeklyReports :many
select * from weekly_reports
order by week_start desc
limit $1 offset $2;

-- name: CountWeeklyReports :one
select count(*) from weekly_reports;

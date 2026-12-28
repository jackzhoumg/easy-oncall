-- name: CreateEscalationPolicy :one
insert into escalation_policies (name, ack_timeout_seconds, ack_escalate_seconds, loop_last_level)
values ($1, $2, $3, $4)
returning *;

-- name: GetEscalationPolicy :one
select * from escalation_policies where id = $1;

-- name: GetEscalationPolicyByName :one
select * from escalation_policies where name = $1;

-- name: ListEscalationPolicies :many
select * from escalation_policies order by created_at;

-- name: UpdateEscalationPolicy :one
update escalation_policies
set name = $2,
    ack_timeout_seconds = $3,
    ack_escalate_seconds = $4,
    loop_last_level = $5
where id = $1
returning *;

-- name: DeleteEscalationPolicy :exec
delete from escalation_policies where id = $1;

-- name: CreateEscalationStep :one
insert into escalation_steps (policy_id, step_order, wait_seconds, target_type, target_id)
values ($1, $2, $3, $4, $5)
returning *;

-- name: ListEscalationSteps :many
select * from escalation_steps where policy_id = $1 order by step_order;

-- name: DeleteEscalationSteps :exec
delete from escalation_steps where policy_id = $1;

-- name: CountServicesByPolicy :one
select count(*) from services where escalation_policy_id = $1;

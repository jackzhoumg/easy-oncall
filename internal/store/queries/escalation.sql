-- name: CreateEscalationPolicy :one
insert into escalation_policies (name, ack_timeout_seconds, ack_escalate_seconds, loop_last_level)
values ($1, $2, $3, $4)
returning *;

-- name: GetEscalationPolicy :one
select * from escalation_policies where id = $1;

-- name: GetEscalationPolicyByName :one
select * from escalation_policies where name = $1;

-- name: GetBuiltinEscalationPolicy :one
select * from escalation_policies where builtin = true;

-- name: MarkEscalationPolicyBuiltin :one
update escalation_policies
set builtin = true,
    updated_at = now()
where id = $1
returning *;

-- name: ListEscalationPolicies :many
select * from escalation_policies order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountEscalationPolicies :one
select count(*) from escalation_policies;

-- name: UpdateEscalationPolicy :one
update escalation_policies
set name = $2,
    ack_timeout_seconds = $3,
    ack_escalate_seconds = $4,
    loop_last_level = $5,
    notify_delay_seconds = $6,
    message_template = $7,
    updated_at = now()
where id = $1
returning *;

-- name: CreateServiceEscalationRule :one
insert into service_escalation_rules (
  service_id, policy_id, priority, match_severities, match_labels, hours_start, hours_end
) values (
  $1, $2, $3, $4, $5, $6, $7
)
returning *;

-- name: ListServiceEscalationRules :many
select * from service_escalation_rules
where service_id = $1
order by priority, id;

-- name: DeleteServiceEscalationRules :exec
delete from service_escalation_rules where service_id = $1;

-- name: UpdateEscalationPolicyChannels :one
update escalation_policies
set app_channel_id = $2,
    group_channel_id = $3,
    updated_at = now()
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

-- name: UpdateEscalationStepTarget :exec
update escalation_steps
set target_type = $2,
    target_id = $3
where id = $1;

-- name: CountServicesByPolicy :one
select count(*) from services where escalation_policy_id = $1;

-- name: CountServiceEscalationRulesByPolicy :one
select count(*) from service_escalation_rules where policy_id = $1;

-- name: CountEscalationStepsByTarget :one
select count(*) from escalation_steps where target_type = $1 and target_id = $2;

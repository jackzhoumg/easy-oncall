-- name: CreateInhibitionRule :one
insert into inhibition_rules (name, source_matchers, target_matchers, equal_labels, enabled)
values ($1, $2, $3, $4, $5)
returning *;

-- name: GetInhibitionRule :one
select * from inhibition_rules where id = $1;

-- name: ListInhibitionRules :many
select * from inhibition_rules
order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountInhibitionRules :one
select count(*) from inhibition_rules;

-- name: ListEnabledInhibitionRules :many
select * from inhibition_rules
where enabled = true
order by created_at, id;

-- name: UpdateInhibitionRule :one
update inhibition_rules
set name = $2,
    source_matchers = $3,
    target_matchers = $4,
    equal_labels = $5,
    enabled = $6,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteInhibitionRule :exec
delete from inhibition_rules where id = $1;

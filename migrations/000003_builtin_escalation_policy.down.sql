drop index if exists escalation_policies_one_builtin_idx;
alter table escalation_policies drop column if exists builtin;

alter table escalation_policies add column if not exists builtin boolean not null default false;
create unique index if not exists escalation_policies_one_builtin_idx
  on escalation_policies (builtin)
  where builtin;

alter table users add column if not exists updated_at timestamptz not null default now();
alter table teams add column if not exists updated_at timestamptz not null default now();
alter table services add column if not exists updated_at timestamptz not null default now();
alter table escalation_policies add column if not exists updated_at timestamptz not null default now();

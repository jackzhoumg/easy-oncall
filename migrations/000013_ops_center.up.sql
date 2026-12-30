alter table integrations
  add column if not exists source text not null default 'webhook',
  add column if not exists last_event_at timestamptz,
  add column if not exists first_event_at timestamptz,
  add column if not exists no_event_after_seconds int not null default 0,
  add column if not exists extra_labels jsonb not null default '{}'::jsonb,
  add column if not exists field_mapping jsonb not null default '{}'::jsonb,
  add column if not exists drop_matchers jsonb not null default '[]'::jsonb,
  add column if not exists no_event_open boolean not null default false;

alter table integrations drop constraint if exists integrations_source_check;
alter table integrations add constraint integrations_source_check
  check (source in ('webhook', 'alertmanager', 'nightingale', 'zabbix', 'probe'));

update integrations set source = type where source = 'webhook' and type in ('alertmanager', 'probe');

create table if not exists integration_routes (
  id uuid primary key default gen_random_uuid(),
  integration_id uuid not null references integrations(id) on delete cascade,
  priority int not null default 0,
  matchers jsonb not null default '[]'::jsonb,
  service_id uuid not null references services(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists integration_routes_integration_id_idx
  on integration_routes (integration_id, priority, id);

alter table escalation_policies
  add column if not exists notify_delay_seconds int not null default 0,
  add column if not exists message_template text not null default '';

create table if not exists service_escalation_rules (
  id uuid primary key default gen_random_uuid(),
  service_id uuid not null references services(id) on delete cascade,
  policy_id uuid not null references escalation_policies(id),
  priority int not null default 0,
  match_severities text[] not null default '{}',
  match_labels jsonb not null default '[]'::jsonb,
  hours_start text,
  hours_end text,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists service_escalation_rules_service_id_idx
  on service_escalation_rules (service_id, priority, id);

alter table schedules
  add column if not exists weekday_mask int not null default 127,
  add column if not exists handoff_notify boolean not null default false,
  add column if not exists last_handoff_notified_at timestamptz;

create table if not exists schedule_layers (
  id uuid primary key default gen_random_uuid(),
  schedule_id uuid not null references schedules(id) on delete cascade,
  name text not null,
  rotation text not null check (rotation in ('daily', 'weekly', 'hours')),
  interval_hours int,
  participants uuid[] not null,
  starts_at timestamptz not null,
  start_hour int not null default 0,
  end_hour int not null default 24,
  weekday_mask int not null default 127,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists schedule_layers_schedule_id_idx
  on schedule_layers (schedule_id, start_hour, id);

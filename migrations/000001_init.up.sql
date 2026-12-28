create extension if not exists pgcrypto;

create table users (
  id uuid primary key default gen_random_uuid(),
  username text not null unique,
  password_hash text not null,
  display_name text not null,
  role text not null check (role in ('admin', 'member')),
  wecom_userid text,
  feishu_open_id text,
  phone text,
  created_at timestamptz not null default now()
);

create table sessions (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id),
  token_hash text not null unique,
  expires_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table teams (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  created_at timestamptz not null default now()
);

create table team_members (
  team_id uuid not null references teams(id),
  user_id uuid not null references users(id),
  primary key (team_id, user_id)
);

create table escalation_policies (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  ack_timeout_seconds int not null default 1800,
  ack_escalate_seconds int not null default 900,
  loop_last_level boolean not null default true,
  created_at timestamptz not null default now()
);

create table escalation_steps (
  id uuid primary key default gen_random_uuid(),
  policy_id uuid not null references escalation_policies(id) on delete cascade,
  step_order int not null,
  wait_seconds int not null default 300,
  target_type text not null check (target_type in ('user', 'team', 'schedule')),
  target_id uuid not null,
  unique (policy_id, step_order)
);

create table services (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  escalation_policy_id uuid not null references escalation_policies(id),
  aggregate_window_seconds int not null default 300,
  ignore_labels text[] not null default '{}',
  created_at timestamptz not null default now()
);

create table integrations (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  type text not null check (type in ('webhook', 'alertmanager')),
  key_hash text not null unique,
  key_suffix text not null,
  default_service_id uuid references services(id),
  enabled boolean not null default true,
  created_at timestamptz not null default now()
);

create table notification_channels (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  type text not null check (type in ('wecom_bot', 'wecom_app', 'feishu_bot', 'feishu_app')),
  secret_ciphertext bytea not null,
  secret_suffix text not null,
  enabled boolean not null default true,
  created_at timestamptz not null default now()
);

create table schedules (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  rotation text not null check (rotation in ('daily', 'weekly', 'hours')),
  interval_hours int,
  participants uuid[] not null,
  starts_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table schedule_overrides (
  id uuid primary key default gen_random_uuid(),
  schedule_id uuid not null references schedules(id) on delete cascade,
  user_id uuid not null references users(id),
  starts_at timestamptz not null,
  ends_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table alerts (
  id uuid primary key default gen_random_uuid(),
  integration_id uuid not null references integrations(id),
  event_id text,
  fingerprint text not null,
  service_id uuid not null references services(id),
  title text not null,
  severity text not null check (severity in ('P1', 'P2', 'P3')),
  status text not null check (status in ('firing', 'resolved')),
  labels jsonb not null default '{}',
  annotations jsonb not null default '{}',
  starts_at timestamptz not null,
  last_seen_at timestamptz not null,
  occurrence_count int not null default 1,
  unique (integration_id, event_id)
);

create table incidents (
  id uuid primary key default gen_random_uuid(),
  service_id uuid not null references services(id),
  fingerprint text not null,
  alert_name text,
  title text not null,
  severity text not null check (severity in ('P1', 'P2', 'P3')),
  status text not null check (status in ('Triggered', 'Acknowledged', 'Snoozed', 'Resolved', 'Suppressed')),
  assignee_id uuid references users(id),
  acknowledged_at timestamptz,
  resolved_at timestamptz,
  snoozed_until timestamptz,
  monitor_recovered boolean not null default false,
  resolve_reason text,
  occurrence_count int not null default 1,
  version int not null default 1,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index incidents_open_fingerprint_idx
  on incidents (service_id, fingerprint)
  where status <> 'Resolved';

create table incident_alerts (
  incident_id uuid not null references incidents(id) on delete cascade,
  alert_id uuid not null references alerts(id) on delete cascade,
  primary key (incident_id, alert_id)
);

create table incident_events (
  id uuid primary key default gen_random_uuid(),
  incident_id uuid not null references incidents(id) on delete cascade,
  actor_id uuid references users(id),
  source text not null check (source in ('ui', 'wecom', 'feishu', 'system')),
  action text not null,
  detail jsonb not null default '{}',
  created_at timestamptz not null default now()
);

create table silences (
  id uuid primary key default gen_random_uuid(),
  service_id uuid references services(id),
  matchers jsonb not null default '{}',
  starts_at timestamptz not null,
  ends_at timestamptz not null,
  created_by uuid not null references users(id),
  comment text not null default '',
  created_at timestamptz not null default now()
);

create table jobs (
  id uuid primary key default gen_random_uuid(),
  kind text not null,
  payload jsonb not null,
  run_at timestamptz not null,
  locked_at timestamptz,
  attempts int not null default 0,
  last_error text,
  unique_key text unique,
  created_at timestamptz not null default now()
);

create index jobs_due_idx on jobs (run_at) where locked_at is null;

create table notification_deliveries (
  id uuid primary key default gen_random_uuid(),
  incident_id uuid not null references incidents(id) on delete cascade,
  channel_id uuid not null references notification_channels(id),
  user_id uuid references users(id),
  external_id text,
  status text not null,
  created_at timestamptz not null default now()
);

create table probes (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  location text not null check (location in ('internal', 'external')),
  allow_private_targets boolean not null default false,
  created_at timestamptz not null default now()
);

create table monitors (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  type text not null,
  enabled boolean not null default true,
  spec jsonb not null default '{}',
  created_at timestamptz not null default now()
);

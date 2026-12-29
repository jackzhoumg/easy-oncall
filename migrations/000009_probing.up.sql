alter table integrations drop constraint if exists integrations_type_check;
alter table integrations add constraint integrations_type_check
  check (type in ('webhook', 'alertmanager', 'probe'));

alter table probes
  add column if not exists status text not null default 'pending',
  add column if not exists last_heartbeat_at timestamptz,
  add column if not exists updated_at timestamptz not null default now();

alter table probes drop constraint if exists probes_status_check;
alter table probes add constraint probes_status_check
  check (status in ('pending', 'online', 'offline'));

alter table monitors
  add column if not exists service_id uuid references services(id),
  add column if not exists severity text not null default 'P2',
  add column if not exists interval_seconds int not null default 30,
  add column if not exists timeout_seconds int not null default 5,
  add column if not exists fail_threshold int not null default 3,
  add column if not exists recover_threshold int not null default 2,
  add column if not exists heartbeat_token_hash text,
  add column if not exists last_status text not null default 'pending',
  add column if not exists last_latency_ms int,
  add column if not exists last_checked_at timestamptz,
  add column if not exists deleted_at timestamptz,
  add column if not exists updated_at timestamptz not null default now();

alter table monitors drop constraint if exists monitors_severity_check;
alter table monitors add constraint monitors_severity_check
  check (severity in ('P1', 'P2', 'P3'));

create table if not exists probe_credentials (
  probe_id uuid primary key references probes(id) on delete cascade,
  register_token_hash text not null unique,
  credential_hash text unique,
  registered_at timestamptz
);

create table if not exists monitor_probes (
  monitor_id uuid not null references monitors(id) on delete cascade,
  probe_id uuid not null references probes(id) on delete cascade,
  primary key (monitor_id, probe_id)
);

create table if not exists monitor_results (
  id uuid primary key default gen_random_uuid(),
  monitor_id uuid not null references monitors(id),
  probe_id uuid not null references probes(id),
  ok boolean not null,
  latency_ms int not null default 0,
  error text not null default '',
  detail jsonb not null default '{}',
  checked_at timestamptz not null,
  unique (monitor_id, probe_id, checked_at)
);

create index if not exists monitor_results_checked_at_idx on monitor_results (checked_at);
create index if not exists monitor_results_monitor_checked_idx on monitor_results (monitor_id, checked_at desc);

create table if not exists monitor_probe_states (
  monitor_id uuid not null references monitors(id) on delete cascade,
  probe_id uuid not null references probes(id) on delete cascade,
  consecutive_fail int not null default 0,
  consecutive_success int not null default 0,
  failed boolean not null default false,
  last_ok boolean,
  last_latency_ms int,
  last_error text not null default '',
  last_checked_at timestamptz,
  primary key (monitor_id, probe_id)
);

create table if not exists monitor_states (
  monitor_id uuid primary key references monitors(id) on delete cascade,
  consecutive_fail int not null default 0,
  consecutive_success int not null default 0,
  firing boolean not null default false,
  firing_kind text not null default '',
  last_heartbeat_at timestamptz,
  last_eval_at timestamptz,
  cert_alert_days int,
  cert_expires_at timestamptz
);

create table if not exists heartbeats (
  id uuid primary key default gen_random_uuid(),
  monitor_id uuid not null references monitors(id) on delete cascade,
  received_at timestamptz not null default now()
);

create index if not exists heartbeats_monitor_received_idx on heartbeats (monitor_id, received_at desc);

create table if not exists probe_test_requests (
  id uuid primary key default gen_random_uuid(),
  probe_id uuid not null references probes(id) on delete cascade,
  monitor_id uuid references monitors(id) on delete set null,
  monitor_type text not null,
  spec jsonb not null default '{}',
  timeout_seconds int not null default 5,
  status text not null default 'pending' check (status in ('pending', 'done')),
  result jsonb,
  created_at timestamptz not null default now(),
  finished_at timestamptz
);

create table if not exists status_pages (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  slug text not null unique,
  public boolean not null default false,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table if not exists status_page_monitors (
  status_page_id uuid not null references status_pages(id) on delete cascade,
  monitor_id uuid not null references monitors(id) on delete cascade,
  primary key (status_page_id, monitor_id)
);

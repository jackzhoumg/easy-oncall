drop table if exists status_page_monitors;
drop table if exists status_pages;
drop table if exists probe_test_requests;
drop table if exists heartbeats;
drop table if exists monitor_states;
drop table if exists monitor_probe_states;
drop table if exists monitor_results;
drop table if exists monitor_probes;
drop table if exists probe_credentials;

alter table monitors
  drop column if exists service_id,
  drop column if exists severity,
  drop column if exists interval_seconds,
  drop column if exists timeout_seconds,
  drop column if exists fail_threshold,
  drop column if exists recover_threshold,
  drop column if exists heartbeat_token_hash,
  drop column if exists last_status,
  drop column if exists last_latency_ms,
  drop column if exists last_checked_at,
  drop column if exists deleted_at,
  drop column if exists updated_at;

alter table probes
  drop column if exists status,
  drop column if exists last_heartbeat_at,
  drop column if exists updated_at;

alter table integrations drop constraint if exists integrations_type_check;
alter table integrations add constraint integrations_type_check
  check (type in ('webhook', 'alertmanager'));

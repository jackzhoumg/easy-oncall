drop table if exists schedule_layers;
drop table if exists service_escalation_rules;
drop table if exists integration_routes;

alter table schedules
  drop column if exists weekday_mask,
  drop column if exists handoff_notify,
  drop column if exists last_handoff_notified_at;

alter table escalation_policies
  drop column if exists notify_delay_seconds,
  drop column if exists message_template;

alter table integrations
  drop constraint if exists integrations_source_check,
  drop column if exists source,
  drop column if exists last_event_at,
  drop column if exists first_event_at,
  drop column if exists no_event_after_seconds,
  drop column if exists extra_labels,
  drop column if exists field_mapping,
  drop column if exists drop_matchers,
  drop column if exists no_event_open;

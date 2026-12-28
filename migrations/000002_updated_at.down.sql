alter table users drop column if exists updated_at;
alter table teams drop column if exists updated_at;
alter table services drop column if exists updated_at;
alter table escalation_policies drop column if exists updated_at;

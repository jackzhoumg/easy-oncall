alter table escalation_policies drop column if exists group_channel_id;
alter table escalation_policies drop column if exists app_channel_id;
alter table notification_channels drop column if exists updated_at;

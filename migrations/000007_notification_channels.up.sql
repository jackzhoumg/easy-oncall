alter table notification_channels add column if not exists updated_at timestamptz not null default now();

alter table escalation_policies
  add column if not exists app_channel_id uuid references notification_channels(id),
  add column if not exists group_channel_id uuid references notification_channels(id);

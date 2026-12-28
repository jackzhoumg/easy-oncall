-- name: CreateNotificationChannel :one
insert into notification_channels (name, type, secret_ciphertext, secret_suffix, enabled)
values ($1, $2, $3, $4, $5)
returning *;

-- name: GetNotificationChannel :one
select * from notification_channels where id = $1;

-- name: ListNotificationChannels :many
select * from notification_channels order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountNotificationChannels :one
select count(*) from notification_channels;

-- name: ListEnabledNotificationChannelsByType :many
select * from notification_channels
where enabled = true and type = $1
order by updated_at desc, id desc;

-- name: UpdateNotificationChannel :one
update notification_channels
set name = $2,
    secret_ciphertext = $3,
    secret_suffix = $4,
    enabled = $5,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteNotificationChannel :exec
delete from notification_channels where id = $1;

-- name: CountPoliciesByChannel :one
select count(*) from escalation_policies
where app_channel_id = $1 or group_channel_id = $1;

-- name: CountDeliveriesByChannel :one
select count(*) from notification_deliveries where channel_id = $1;

-- name: CreateNotificationDelivery :one
insert into notification_deliveries (incident_id, channel_id, user_id, external_id, status)
values ($1, $2, $3, $4, $5)
returning *;

-- name: ListNotificationDeliveriesByIncident :many
select * from notification_deliveries
where incident_id = $1
order by created_at, id;

-- name: SetWeComDeliveryResponseCode :exec
update notification_deliveries d
set response_code = $1
from notification_channels c
where d.channel_id = c.id
  and c.type = 'wecom_app'
  and d.incident_id = $2
  and d.user_id = $3
  and d.status = 'sent';

-- name: GetUserByWecomUserID :one
select * from users where wecom_userid = $1;

-- name: GetUserByFeishuOpenID :one
select * from users where feishu_open_id = $1;

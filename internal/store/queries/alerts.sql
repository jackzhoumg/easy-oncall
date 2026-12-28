-- name: CreateAlert :one
insert into alerts (
  integration_id, event_id, fingerprint, service_id, title, severity, status,
  labels, annotations, starts_at, last_seen_at
) values (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
)
returning *;

-- name: GetAlertByIntegrationEventID :one
select * from alerts where integration_id = $1 and event_id = $2;

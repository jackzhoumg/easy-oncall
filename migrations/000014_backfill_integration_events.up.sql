update integrations i
set
  first_event_at = coalesce(i.first_event_at, sub.first_at),
  last_event_at = coalesce(i.last_event_at, sub.last_at)
from (
  select integration_id,
         min(starts_at) as first_at,
         max(last_seen_at) as last_at
  from alerts
  group by integration_id
) sub
where i.id = sub.integration_id;

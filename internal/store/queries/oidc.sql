-- name: GetOIDCSettings :one
select * from oidc_settings where id = true;

-- name: UpsertOIDCSettings :one
insert into oidc_settings (
  id, enabled, issuer, client_id, client_secret_ciphertext,
  email_claim, username_claim, phone_claim, subject_claim, scopes,
  auto_create, force_sso, sync_roles, role_claim, default_roles,
  sync_teams, team_claim, default_team_ids, updated_at
) values (
  true, $1, $2, $3, $4,
  $5, $6, $7, $8, $9,
  $10, $11, $12, $13, $14,
  $15, $16, $17, now()
)
on conflict (id) do update set
  enabled = excluded.enabled,
  issuer = excluded.issuer,
  client_id = excluded.client_id,
  client_secret_ciphertext = excluded.client_secret_ciphertext,
  email_claim = excluded.email_claim,
  username_claim = excluded.username_claim,
  phone_claim = excluded.phone_claim,
  subject_claim = excluded.subject_claim,
  scopes = excluded.scopes,
  auto_create = excluded.auto_create,
  force_sso = excluded.force_sso,
  sync_roles = excluded.sync_roles,
  role_claim = excluded.role_claim,
  default_roles = excluded.default_roles,
  sync_teams = excluded.sync_teams,
  team_claim = excluded.team_claim,
  default_team_ids = excluded.default_team_ids,
  updated_at = now()
returning *;

-- name: GetUserByOIDCIdentity :one
select u.*
from user_oidc_identities i
join users u on u.id = i.user_id
where i.issuer = $1 and i.subject = $2;

-- name: BindUserOIDCIdentity :exec
insert into user_oidc_identities (issuer, subject, user_id)
values ($1, $2, $3)
on conflict (issuer, subject) do update set user_id = excluded.user_id;

-- name: CreateOIDCLoginState :exec
insert into oidc_login_states (state, nonce, code_verifier, redirect_uri, expires_at)
values ($1, $2, $3, $4, $5);

-- name: GetOIDCLoginState :one
select * from oidc_login_states where state = $1 and expires_at > now();

-- name: DeleteOIDCLoginState :exec
delete from oidc_login_states where state = $1;

-- name: DeleteExpiredOIDCLoginStates :exec
delete from oidc_login_states where expires_at <= now();

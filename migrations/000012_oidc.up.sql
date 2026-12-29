alter table users add column email text unique;

create table oidc_settings (
  id boolean primary key default true check (id),
  enabled boolean not null default false,
  issuer text not null default '',
  client_id text not null default '',
  client_secret_ciphertext bytea,
  email_claim text not null default 'email',
  username_claim text not null default 'preferred_username',
  phone_claim text not null default 'phone_number',
  subject_claim text not null default 'sub',
  scopes text[] not null default array['openid', 'profile', 'email', 'phone'],
  auto_create boolean not null default false,
  force_sso boolean not null default false,
  sync_roles boolean not null default false,
  role_claim text not null default 'roles',
  default_roles text[] not null default '{}',
  sync_teams boolean not null default false,
  team_claim text not null default 'teams',
  default_team_ids uuid[] not null default '{}',
  updated_at timestamptz not null default now()
);

insert into oidc_settings (id) values (true);

create table user_oidc_identities (
  issuer text not null,
  subject text not null,
  user_id uuid not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (issuer, subject)
);

create index user_oidc_identities_user_id_idx on user_oidc_identities (user_id);

create table oidc_login_states (
  state text primary key,
  nonce text not null,
  code_verifier text not null,
  redirect_uri text not null,
  expires_at timestamptz not null
);

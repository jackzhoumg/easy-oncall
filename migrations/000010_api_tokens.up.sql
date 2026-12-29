create table api_tokens (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id),
  name text not null,
  token_hash text not null unique,
  token_suffix text not null,
  created_at timestamptz not null default now()
);

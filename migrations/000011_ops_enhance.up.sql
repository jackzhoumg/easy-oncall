-- 第三期增强：抑制规则、知识库、周报。
-- 抑制类似 Alertmanager inhibit：源故障还在 firing 时，匹配的目标告警不通知。

create table inhibition_rules (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  source_matchers jsonb not null default '{}',
  target_matchers jsonb not null default '{}',
  equal_labels text[] not null default '{}',
  enabled boolean not null default true,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table kb_articles (
  id uuid primary key default gen_random_uuid(),
  title text not null,
  body text not null,
  service_id uuid references services(id),
  matchers jsonb not null default '{}',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table weekly_reports (
  id uuid primary key default gen_random_uuid(),
  week_start timestamptz not null unique,
  week_end timestamptz not null,
  payload jsonb not null,
  created_at timestamptz not null default now()
);

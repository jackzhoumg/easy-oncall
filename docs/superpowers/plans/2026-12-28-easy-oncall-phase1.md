# Easy Oncall 第一期 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 做出可本地演示的值班闭环：接入告警、降噪、排班升级、企微/飞书通知、值班台处理与基础统计。

**Architecture:** `api` 是唯一写入口，负责登录、配置、接入、回调和人工操作。`worker` 用 PostgreSQL 任务表做聚合后的通知、升级、延时到期和重试。前端构建成静态文件，由 `web` 容器托管。Alert 与 Incident 分表。

**Tech Stack:** Go 1.27.5，PostgreSQL 19.0，Node.js 26.15.1，React 19.3，TypeScript 7.1，Vite 8.4，Tailwind CSS 4.3，shadcn/ui，TanStack Query 5，TanStack Table 9，React Router 8，cmdk 1.1，Recharts 3，pgx 5.14，sqlc 1.32，golang-migrate 4.20。

## Global Constraints

- 只用官方稳定版。不用 alpha、beta、rc、nightly、canary。
- 主版本锁定，补丁版本跟随该主版本的最新稳定补丁。开工当天再核对一次补丁号。
- 前端依赖写入 lockfile，Go 依赖写入 `go.mod` / `go.sum`。
- 镜像标签固定到具体版本，PostgreSQL 使用 `postgres:19.0`，不用 `latest`。
- 大版本升级单独立项，不和业务功能混在一次改动里。
- 后端 Go，数据库 PostgreSQL。
- 前端使用 React 19 + TypeScript + Vite + Tailwind CSS + shadcn/ui + TanStack Query + TanStack Table + React Router + cmdk + Recharts。
- 第一期不做 Next.js、Zustand、FullCalendar、ECharts。
- 前端默认浅色，提供暗色切换。排班用自绘周时间轴。
- 通知第一期只做企业微信和飞书。
- Incident 状态固定 5 个：`Triggered`、`Acknowledged`、`Snoozed`、`Resolved`、`Suppressed`。
- 时区固定 `Asia/Shanghai`。时间一律存 UTC，页面按 `Asia/Shanghai` 显示。
- 平台 API 是唯一写入口。
- 第一期实现通知渠道插件接口。Monitor、Probe 只预留数据表和包目录，不实现拨测业务。
- 登录第一期用本地账号密码。管理员创建用户。不做 SSO。
- 角色只有 `admin` 和 `member`。
- 每个任务结束必须提交一次 git commit。若仓库还不存在，先 `git init`。

---

## File Structure

```text
go.mod
Makefile
README.md
.gitignore
cmd/api/main.go
cmd/worker/main.go
internal/config/config.go
internal/crypto/secret.go
internal/store/db.go
internal/store/migrate.go
internal/store/queries/*.sql
internal/store/sqlc/*
internal/auth/password.go
internal/auth/session.go
internal/httpapi/server.go
internal/httpapi/middleware.go
internal/httpapi/auth.go
internal/httpapi/users.go
internal/httpapi/services.go
internal/httpapi/schedules.go
internal/httpapi/escalation.go
internal/httpapi/integrations.go
internal/httpapi/channels.go
internal/httpapi/silences.go
internal/httpapi/incidents.go
internal/httpapi/ingest.go
internal/httpapi/callbacks.go
internal/httpapi/stats.go
internal/ingest/normalize.go
internal/ingest/fingerprint.go
internal/alert/processor.go
internal/incident/machine.go
internal/schedule/rotate.go
internal/escalate/engine.go
internal/notify/channel.go
internal/notify/wecom/bot.go
internal/notify/wecom/app.go
internal/notify/feishu/bot.go
internal/notify/feishu/app.go
internal/jobs/queue.go
internal/stats/overview.go
internal/monitor/doc.go
migrations/000001_init.up.sql
migrations/000001_init.down.sql
deploy/compose/docker-compose.yml
deploy/compose/api.Dockerfile
deploy/compose/worker.Dockerfile
deploy/compose/web.Dockerfile
web/package.json
web/src/main.tsx
web/src/app.tsx
web/src/pages/*
web/src/components/*
web/src/features/incidents/*
web/src/features/schedules/*
web/src/features/settings/*
```

`internal/monitor/doc.go` 只声明第二期包，不写拨测逻辑。

---

### Task 1: 仓库骨架与本地依赖

**Files:**
- Create: `.gitignore`
- Create: `go.mod`
- Create: `Makefile`
- Create: `README.md`
- Create: `deploy/compose/docker-compose.yml`
- Create: `internal/monitor/doc.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Consumes: 无
- Produces: `config.Load() (config.Config, error)`，字段 `HTTPAddr`、`DatabaseURL`、`MasterKey`、`SessionCookieName`

- [ ] **Step 1: Write the failing test**

```go
package config

import "testing"

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("EASYONCALL_DATABASE_URL", "")
	t.Setenv("EASYONCALL_MASTER_KEY", "0123456789abcdef0123456789abcdef")
	_, err := Load()
	if err == nil {
		t.Fatal("expected error when DATABASE_URL is empty")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/config -count=1`
Expected: FAIL，提示 `Load` 未定义或包不存在

- [ ] **Step 3: Write minimal implementation**

创建 `go.mod`：

```bash
go mod init github.com/jackzhoumg/easy-oncall
```

`internal/config/config.go`：

```go
package config

import (
	"fmt"
	"os"
)

type Config struct {
	HTTPAddr          string
	DatabaseURL       string
	MasterKey         string
	SessionCookieName string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:          getenv("EASYONCALL_HTTP_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("EASYONCALL_DATABASE_URL"),
		MasterKey:         os.Getenv("EASYONCALL_MASTER_KEY"),
		SessionCookieName: getenv("EASYONCALL_SESSION_COOKIE", "easy_oncall_session"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("EASYONCALL_DATABASE_URL is required")
	}
	if len(cfg.MasterKey) != 32 {
		return Config{}, fmt.Errorf("EASYONCALL_MASTER_KEY must be 32 bytes")
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
```

`deploy/compose/docker-compose.yml`：

```yaml
services:
  postgres:
    image: postgres:19.0
    environment:
      POSTGRES_USER: easyoncall
      POSTGRES_PASSWORD: easyoncall
      POSTGRES_DB: easyoncall
    ports:
      - "5432:5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U easyoncall -d easyoncall"]
      interval: 5s
      timeout: 3s
      retries: 20
```

`internal/monitor/doc.go`：

```go
// Package monitor 预留给第二期拨测，第一期不实现业务逻辑。
package monitor
```

`.gitignore`：

```text
/bin/
/web/node_modules/
/web/dist/
.env
.DS_Store
```

`Makefile`：

```makefile
.PHONY: test db-up
test:
	go test ./...
db-up:
	docker compose -f deploy/compose/docker-compose.yml up -d postgres
```

`README.md` 写明：需要 Go 1.27.5、Node 26.15.1、Docker；`make db-up` 后设置 `EASYONCALL_DATABASE_URL` 和 32 字节 `EASYONCALL_MASTER_KEY`。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/config -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add .gitignore go.mod Makefile README.md deploy/compose/docker-compose.yml internal/config internal/monitor
git commit -m "chore: scaffold repo, config loader, and postgres compose"
```

---

### Task 2: 数据库迁移与 sqlc

**Files:**
- Create: `migrations/000001_init.up.sql`
- Create: `migrations/000001_init.down.sql`
- Create: `internal/store/db.go`
- Create: `internal/store/migrate.go`
- Create: `sqlc.yaml`
- Create: `internal/store/queries/users.sql`
- Test: `internal/store/migrate_test.go`

**Interfaces:**
- Consumes: `config.Config.DatabaseURL`
- Produces: `store.Open(ctx, databaseURL) (*store.DB, error)`，`store.Migrate(databaseURL) error`，表 `users`、`sessions`、`teams`、`team_members`、`services`、`integrations`、`alerts`、`incidents`、`incident_alerts`、`incident_events`、`schedules`、`schedule_overrides`、`escalation_policies`、`escalation_steps`、`notification_channels`、`silences`、`jobs`、`notification_deliveries`、`monitors`、`probes`

- [ ] **Step 1: Write the failing test**

```go
package store

import (
	"context"
	"os"
	"testing"
)

func TestMigrateCreatesUsersTable(t *testing.T) {
	dsn := os.Getenv("EASYONCALL_DATABASE_URL")
	if dsn == "" {
		t.Skip("EASYONCALL_DATABASE_URL not set")
	}
	if err := Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(context.Background(), `select count(*) from users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `make db-up && EASYONCALL_DATABASE_URL=postgres://easyoncall:easyoncall@127.0.0.1:5432/easyoncall?sslmode=disable go test ./internal/store -count=1`
Expected: FAIL，`Migrate` 未定义

- [ ] **Step 3: Write minimal implementation**

`migrations/000001_init.up.sql` 必须包含：

```sql
create extension if not exists pgcrypto;

create table users (
  id uuid primary key default gen_random_uuid(),
  username text not null unique,
  password_hash text not null,
  display_name text not null,
  role text not null check (role in ('admin', 'member')),
  wecom_userid text,
  feishu_open_id text,
  phone text,
  created_at timestamptz not null default now()
);

create table sessions (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id),
  token_hash text not null unique,
  expires_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table teams (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  created_at timestamptz not null default now()
);

create table team_members (
  team_id uuid not null references teams(id),
  user_id uuid not null references users(id),
  primary key (team_id, user_id)
);

create table escalation_policies (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  ack_timeout_seconds int not null default 1800,
  ack_escalate_seconds int not null default 900,
  loop_last_level boolean not null default true,
  created_at timestamptz not null default now()
);

create table escalation_steps (
  id uuid primary key default gen_random_uuid(),
  policy_id uuid not null references escalation_policies(id) on delete cascade,
  step_order int not null,
  wait_seconds int not null default 300,
  target_type text not null check (target_type in ('user', 'team', 'schedule')),
  target_id uuid not null,
  unique (policy_id, step_order)
);

create table services (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  escalation_policy_id uuid not null references escalation_policies(id),
  aggregate_window_seconds int not null default 300,
  ignore_labels text[] not null default '{}',
  created_at timestamptz not null default now()
);

create table integrations (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  type text not null check (type in ('webhook', 'alertmanager')),
  key_hash text not null unique,
  key_suffix text not null,
  default_service_id uuid references services(id),
  enabled boolean not null default true,
  created_at timestamptz not null default now()
);

create table notification_channels (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  type text not null check (type in ('wecom_bot', 'wecom_app', 'feishu_bot', 'feishu_app')),
  secret_ciphertext bytea not null,
  secret_suffix text not null,
  enabled boolean not null default true,
  created_at timestamptz not null default now()
);

create table schedules (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  rotation text not null check (rotation in ('daily', 'weekly', 'hours')),
  interval_hours int,
  participants uuid[] not null,
  starts_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table schedule_overrides (
  id uuid primary key default gen_random_uuid(),
  schedule_id uuid not null references schedules(id) on delete cascade,
  user_id uuid not null references users(id),
  starts_at timestamptz not null,
  ends_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table alerts (
  id uuid primary key default gen_random_uuid(),
  integration_id uuid not null references integrations(id),
  event_id text,
  fingerprint text not null,
  service_id uuid not null references services(id),
  title text not null,
  severity text not null check (severity in ('P1', 'P2', 'P3')),
  status text not null check (status in ('firing', 'resolved')),
  labels jsonb not null default '{}',
  annotations jsonb not null default '{}',
  starts_at timestamptz not null,
  last_seen_at timestamptz not null,
  occurrence_count int not null default 1,
  unique (integration_id, event_id)
);

create table incidents (
  id uuid primary key default gen_random_uuid(),
  service_id uuid not null references services(id),
  fingerprint text not null,
  alert_name text,
  title text not null,
  severity text not null check (severity in ('P1', 'P2', 'P3')),
  status text not null check (status in ('Triggered', 'Acknowledged', 'Snoozed', 'Resolved', 'Suppressed')),
  assignee_id uuid references users(id),
  acknowledged_at timestamptz,
  resolved_at timestamptz,
  snoozed_until timestamptz,
  monitor_recovered boolean not null default false,
  resolve_reason text,
  occurrence_count int not null default 1,
  version int not null default 1,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index incidents_open_fingerprint_idx
  on incidents (service_id, fingerprint)
  where status <> 'Resolved';

create table incident_alerts (
  incident_id uuid not null references incidents(id) on delete cascade,
  alert_id uuid not null references alerts(id) on delete cascade,
  primary key (incident_id, alert_id)
);

create table incident_events (
  id uuid primary key default gen_random_uuid(),
  incident_id uuid not null references incidents(id) on delete cascade,
  actor_id uuid references users(id),
  source text not null check (source in ('ui', 'wecom', 'feishu', 'system')),
  action text not null,
  detail jsonb not null default '{}',
  created_at timestamptz not null default now()
);

create table silences (
  id uuid primary key default gen_random_uuid(),
  service_id uuid references services(id),
  matchers jsonb not null default '{}',
  starts_at timestamptz not null,
  ends_at timestamptz not null,
  created_by uuid not null references users(id),
  comment text not null default '',
  created_at timestamptz not null default now()
);

create table jobs (
  id uuid primary key default gen_random_uuid(),
  kind text not null,
  payload jsonb not null,
  run_at timestamptz not null,
  locked_at timestamptz,
  attempts int not null default 0,
  last_error text,
  unique_key text unique,
  created_at timestamptz not null default now()
);

create index jobs_due_idx on jobs (run_at) where locked_at is null;

create table notification_deliveries (
  id uuid primary key default gen_random_uuid(),
  incident_id uuid not null references incidents(id) on delete cascade,
  channel_id uuid not null references notification_channels(id),
  user_id uuid references users(id),
  external_id text,
  status text not null,
  created_at timestamptz not null default now()
);

create table probes (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  location text not null check (location in ('internal', 'external')),
  allow_private_targets boolean not null default false,
  created_at timestamptz not null default now()
);

create table monitors (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  type text not null,
  enabled boolean not null default true,
  spec jsonb not null default '{}',
  created_at timestamptz not null default now()
);
```

`migrations/000001_init.down.sql` 按相反依赖顺序 `drop table`。

`internal/store/db.go` 用 `pgxpool` 打开连接。`internal/store/migrate.go` 用 `github.com/golang-migrate/migrate/v4` 执行 `file://migrations`。

`sqlc.yaml`：

```yaml
version: "2"
sql:
  - engine: postgresql
    queries: internal/store/queries
    schema: migrations
    gen:
      go:
        package: sqlc
        out: internal/store/sqlc
        sql_package: pgx/v5
```

`internal/store/queries/users.sql`：

```sql
-- name: GetUserByUsername :one
select * from users where username = $1;

-- name: CreateUser :one
insert into users (username, password_hash, display_name, role, wecom_userid, feishu_open_id, phone)
values ($1, $2, $3, $4, $5, $6, $7)
returning *;
```

- [ ] **Step 4: Run test to verify it passes**

Run: `EASYONCALL_DATABASE_URL=postgres://easyoncall:easyoncall@127.0.0.1:5432/easyoncall?sslmode=disable go test ./internal/store -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add migrations internal/store sqlc.yaml go.mod go.sum
git commit -m "feat: add postgres schema, migrations, and store bootstrap"
```

---

### Task 3: 密码、会话与登录 API

**Files:**
- Create: `internal/auth/password.go`
- Create: `internal/auth/session.go`
- Create: `internal/httpapi/server.go`
- Create: `internal/httpapi/middleware.go`
- Create: `internal/httpapi/auth.go`
- Create: `cmd/api/main.go`
- Test: `internal/auth/password_test.go`
- Test: `internal/httpapi/auth_test.go`

**Interfaces:**
- Consumes: `store.Open`，`users` / `sessions` 表
- Produces: `auth.HashPassword(plain string) (string, error)`，`auth.CheckPassword(hash, plain string) bool`，`POST /api/v1/login` 返回当前用户，Set-Cookie `easy_oncall_session`

- [ ] **Step 1: Write the failing test**

```go
package auth

import "testing"

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("admin-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "admin-pass") {
		t.Fatal("expected password to match")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("expected password to fail")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/auth -count=1`
Expected: FAIL，`HashPassword` 未定义

- [ ] **Step 3: Write minimal implementation**

`internal/auth/password.go` 使用 `golang.org/x/crypto/bcrypt`，cost=12。

`internal/auth/session.go`：

```go
func NewToken() (plain string, hash string, err error)
func HashToken(plain string) string
```

明文 token 用 32 字节随机数 hex。库里只存 SHA256。

`POST /api/v1/login` 请求：

```json
{"username":"admin","password":"admin-pass"}
```

成功：`200`，body `{"id":"...","username":"admin","role":"admin","display_name":"Admin"}`，Cookie `easy_oncall_session`，`HttpOnly`，`SameSite=Lax`，有效期 12 小时。

失败：`401`，`{"error":"invalid_credentials"}`。

启动时若不存在 admin，用环境变量 `EASYONCALL_BOOTSTRAP_ADMIN_PASSWORD` 创建用户 `admin`。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/auth ./internal/httpapi -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/auth internal/httpapi cmd/api
git commit -m "feat: add password login and session cookie"
```

---

### Task 4: 用户、团队、服务与升级策略 CRUD

**Files:**
- Create: `internal/httpapi/users.go`
- Create: `internal/httpapi/services.go`
- Create: `internal/httpapi/escalation.go`
- Modify: `internal/httpapi/server.go`
- Test: `internal/httpapi/services_test.go`

**Interfaces:**
- Consumes: 登录会话，`admin` 角色
- Produces: `CRUD /api/v1/users|teams|services|escalation-policies`；首次启动创建服务 `unrouted` 和只通知 admin 的升级策略

- [ ] **Step 1: Write the failing test**

```go
func TestMemberCannotCreateService(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, memberCookie, "POST", "/api/v1/services", map[string]any{
		"name": "checkout",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if res.Code != 403 {
		t.Fatalf("got %d", res.Code)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/httpapi -run TestMemberCannotCreateService -count=1`
Expected: FAIL，路由不存在或返回不是 403

- [ ] **Step 3: Write minimal implementation**

- `admin` 可创建用户、团队、服务、升级策略。
- `member` 对这些写接口返回 403。
- 团队可包含多名用户。升级步骤的 `target_type=team` 表示通知团队内所有人。
- 服务必须绑定已存在的升级策略。
- 启动时确保存在 `unrouted` 服务。
- 删除服务前若仍有未关闭 Incident 或启用中的 Integration，返回 409。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/httpapi -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/httpapi
git commit -m "feat: add user, service, and escalation policy APIs"
```

---

### Task 5: 排班轮转与当前值班人

**Files:**
- Create: `internal/schedule/rotate.go`
- Create: `internal/httpapi/schedules.go`
- Test: `internal/schedule/rotate_test.go`

**Interfaces:**
- Consumes: `schedules.participants`、`starts_at`、`rotation`、`schedule_overrides`
- Produces: `schedule.OnCall(s Schedule, overrides []Override, at time.Time) (userID string, err error)`，`CRUD /api/v1/schedules`

- [ ] **Step 1: Write the failing test**

```go
func TestWeeklyRotationAndOverride(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	s := Schedule{
		Rotation:     "weekly",
		Participants: []string{"u1", "u2"},
		StartsAt:     start,
	}
	got, err := OnCall(s, nil, start.Add(8*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u2" {
		t.Fatalf("got %s", got)
	}
	got, err = OnCall(s, []Override{{
		UserID:   "u1",
		StartsAt: start.Add(8 * 24 * time.Hour),
		EndsAt:   start.Add(9 * 24 * time.Hour),
	}}, start.Add(8*24*time.Hour+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u1" {
		t.Fatalf("override got %s", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/schedule -count=1`
Expected: FAIL，`OnCall` 未定义

- [ ] **Step 3: Write minimal implementation**

- `daily`：每 24 小时换一人。
- `weekly`：每 7 天换一人。
- `hours`：每 `interval_hours` 换一人。
- 计算时区用 `Asia/Shanghai`。
- 覆盖时间段内返回覆盖用户。历史覆盖只读，不允许改已结束记录。
- 一个 Schedule 同一时刻只产生一名主值班人。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/schedule -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/schedule internal/httpapi/schedules.go
git commit -m "feat: add schedule rotation and overrides"
```

---

### Task 6: Webhook 与 Alertmanager 接入

**Files:**
- Create: `internal/ingest/normalize.go`
- Create: `internal/ingest/fingerprint.go`
- Create: `internal/httpapi/ingest.go`
- Create: `internal/httpapi/integrations.go`
- Test: `internal/ingest/fingerprint_test.go`
- Test: `internal/httpapi/ingest_test.go`

**Interfaces:**
- Consumes: Integration 密钥，服务路由规则
- Produces: `ingest.NormalizeWebhook(payload) (Event, error)`，`ingest.Fingerprint(service, title string, labels map[string]string, ignore []string) string`，`POST /api/v1/integrations/{key}/webhook`，`POST /api/v1/integrations/{key}/alertmanager`

- [ ] **Step 1: Write the failing test**

```go
func TestFingerprintIgnoresConfiguredLabels(t *testing.T) {
	a := Fingerprint("checkout", "HighError", map[string]string{"pod": "a", "job": "api"}, []string{"pod"})
	b := Fingerprint("checkout", "HighError", map[string]string{"pod": "b", "job": "api"}, []string{"pod"})
	if a != b {
		t.Fatal("expected same fingerprint after ignoring pod")
	}
}

func TestWebhookRejectsBadKey(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", "POST", "/api/v1/integrations/bad-key/webhook", map[string]any{
		"title": "x", "severity": "P1", "status": "firing",
	})
	if res.Code != 401 {
		t.Fatalf("got %d", res.Code)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/ingest ./internal/httpapi -count=1`
Expected: FAIL

- [ ] **Step 3: Write minimal implementation**

- 密钥优先读 `Authorization: Bearer`，否则读 path `{key}`。库中只存 SHA256 和末尾 4 位。
- Webhook 必填 `title`、`severity`、`status`。`status` 只能是 `firing` 或 `resolved`。非法字段返回 400。
- `severity` 无法识别时记为 `P3`。`critical/p1`→`P1`，`warning/p2`→`P2`，其余 `P3`。
- 服务路由：payload `service` → label `service` → Integration 默认服务 → `unrouted`。
- 同一 Integration 下相同 `event_id` 再次投递返回 200，不新建 Alert。
- 接入成功只入库 Alert，并写入 `jobs.kind='process_alert'`，接口 1 秒内返回。
- Alertmanager 使用其 `fingerprint`；没有则用 `service + alertname + 排序后的 labels`。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/ingest ./internal/httpapi -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/ingest internal/httpapi/ingest.go internal/httpapi/integrations.go
git commit -m "feat: ingest webhook and alertmanager events"
```

---

### Task 7: 静默、去重、聚合、风暴与恢复

**Files:**
- Create: `internal/alert/processor.go`
- Create: `internal/httpapi/silences.go`
- Test: `internal/alert/processor_test.go`

**Interfaces:**
- Consumes: 已入库 Alert，服务聚合窗口，Silence
- Produces: `alert.Process(ctx, alertID) (incidentID string, err error)`

- [ ] **Step 1: Write the failing test**

```go
func TestDedupDoesNotOpenSecondIncident(t *testing.T) {
	p := newProcessor(t)
	a1 := p.insertAlert("checkout", "fp-1", "HighError", "firing")
	id1, err := p.Process(context.Background(), a1)
	if err != nil {
		t.Fatal(err)
	}
	a2 := p.insertAlert("checkout", "fp-1", "HighError", "firing")
	id2, err := p.Process(context.Background(), a2)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("%s != %s", id1, id2)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/alert -count=1`
Expected: FAIL，`Process` 未定义

- [ ] **Step 3: Write minimal implementation**

处理顺序固定：

1. 命中 Silence：Incident 状态 `Suppressed`，不通知。
2. 同一服务相同 fingerprint 且 Incident 未关闭：只增加次数，不新建。
3. 同一服务相同 `alertname` 的 firing，在聚合窗口内进入同一个未关闭 Incident。默认窗口 5 分钟。
4. 同一服务 1 分钟内新建 Incident 超过 20 个：后续并入「告警风暴」Incident。
5. `resolved`：对应 Alert 恢复。Incident 下全部 Alert 恢复时：
   - `Triggered` → `Resolved`，原因 `auto_resolved`
   - `Acknowledged` 或 `Snoozed`：只设 `monitor_recovered=true`

`Resolved` 后 24 小时内相同 fingerprint 再次 firing：重开原 Incident。超过 24 小时新建。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/alert -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/alert internal/httpapi/silences.go
git commit -m "feat: denoise alerts into incidents"
```

---

### Task 8: Incident 状态机与人工操作 API

**Files:**
- Create: `internal/incident/machine.go`
- Create: `internal/httpapi/incidents.go`
- Test: `internal/incident/machine_test.go`

**Interfaces:**
- Consumes: Incident 当前状态和 `version`
- Produces: `incident.Apply(current Incident, action Action) (Incident, error)`，`GET /api/v1/incidents`，`GET /api/v1/incidents/{id}`，`POST /api/v1/incidents`，`POST .../ack|unack|snooze|reassign|resolve|comments`

- [ ] **Step 1: Write the failing test**

```go
func TestAckAndIllegalResolveFromSuppressed(t *testing.T) {
	inc := Incident{Status: "Triggered", Version: 1}
	next, err := Apply(inc, Action{Type: "ack", ActorID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Acknowledged" || next.Version != 2 {
		t.Fatalf("%+v", next)
	}
	_, err = Apply(Incident{Status: "Suppressed", Version: 1}, Action{Type: "resolve", ActorID: "u1"})
	if err == nil {
		t.Fatal("expected illegal transition")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/incident -count=1`
Expected: FAIL，`Apply` 未定义

- [ ] **Step 3: Write minimal implementation**

合法转换：

- 认领：`Triggered` → `Acknowledged`
- 取消认领：`Acknowledged` → `Triggered`
- 延时：仅 `Acknowledged` → `Snoozed`，时长只能是 15/30/60 分钟，最长 24 小时
- 转交：保持当前状态，更换处理人
- 关闭：`Triggered|Acknowledged|Snoozed` → `Resolved`
- 其他转换返回错误

所有动作写 `incident_events`。更新使用 `where id=$1 and version=$2`，冲突返回 409。

`POST /api/v1/incidents` 用于控制台手动创建 Incident。手动故障没有外部恢复事件，必须人工关闭。

`POST /api/v1/incidents/{id}/comments` 写入时间线，`action=comment`。

列表分页，默认按 `updated_at` 倒序，支持按服务、级别、状态筛选。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/incident ./internal/httpapi -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/incident internal/httpapi/incidents.go
git commit -m "feat: add incident state machine and action APIs"
```

---

### Task 9: 任务队列、升级引擎与 worker

**Files:**
- Create: `internal/jobs/queue.go`
- Create: `internal/escalate/engine.go`
- Create: `cmd/worker/main.go`
- Test: `internal/jobs/queue_test.go`
- Test: `internal/escalate/engine_test.go`

**Interfaces:**
- Consumes: `jobs` 表，升级策略，当前值班人
- Produces: `jobs.Enqueue(ctx, kind, uniqueKey string, payload any, runAt time.Time) error`，`jobs.ClaimDue(ctx, limit int) ([]Job, error)`，`escalate.NotifyStep(ctx, incidentID string, step int) error`

- [ ] **Step 1: Write the failing test**

```go
func TestClaimDueUsesSkipLocked(t *testing.T) {
	q := newQueue(t)
	if err := q.Enqueue(context.Background(), "escalate", "inc-1-step-1", map[string]any{"incident_id": "inc-1"}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	jobs, err := q.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d", len(jobs))
	}
	again, err := q.ClaimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatal("claimed job should not be claimed twice")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/jobs ./internal/escalate -count=1`
Expected: FAIL

- [ ] **Step 3: Write minimal implementation**

`ClaimDue` SQL：

```sql
update jobs
set locked_at = now(), attempts = attempts + 1
where id in (
  select id from jobs
  where locked_at is null and run_at <= now()
  order by run_at
  for update skip locked
  limit $1
)
returning *;
```

升级规则：

- Incident 进入 `Triggered` 时立即通知第一级，并写入下一级等待任务，默认 5 分钟。
- 未认领则升到下一级。
- 认领后取消未执行的未认领升级任务，启动 30 分钟认领后超时；再过 15 分钟仍未关闭，通知最后一级。
- 最后一级后再从第一级重跑 1 轮。仍无人认领则保持 `Triggered`。
- 延时到期仍未关闭：回到 `Triggered`，通知当前值班人。
- 同一用户在一次通知批次中只发一条。
- worker 重启后继续扫到期任务。同一 `unique_key` 不能重复升级。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/jobs ./internal/escalate -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/jobs internal/escalate cmd/worker
git commit -m "feat: add durable job queue and escalation worker"
```

---

### Task 10: 通知插件与企微/飞书

**Files:**
- Create: `internal/notify/channel.go`
- Create: `internal/notify/wecom/bot.go`
- Create: `internal/notify/wecom/app.go`
- Create: `internal/notify/feishu/bot.go`
- Create: `internal/notify/feishu/app.go`
- Create: `internal/httpapi/channels.go`
- Create: `internal/httpapi/callbacks.go`
- Create: `internal/crypto/secret.go`
- Test: `internal/notify/channel_test.go`
- Test: `internal/crypto/secret_test.go`

**Interfaces:**
- Consumes: 渠道密文，Incident，用户 IM 绑定
- Produces:

```go
type Channel interface {
	Send(ctx context.Context, msg Message) error
	Update(ctx context.Context, msg Message) error
	ParseCallback(r *http.Request) (Action, error)
}
```

`POST /api/v1/callbacks/wecom`，`POST /api/v1/callbacks/feishu`

- [ ] **Step 1: Write the failing test**

```go
func TestEncryptRoundTripHidesPlaintext(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	ct, suffix, err := Encrypt(key, "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if suffix != "oken" {
		t.Fatalf("suffix %s", suffix)
	}
	plain, err := Decrypt(key, ct)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "secret-token" {
		t.Fatal(plain)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/crypto ./internal/notify -count=1`
Expected: FAIL

- [ ] **Step 3: Write minimal implementation**

- 密钥用 AES-GCM 加密存储，页面只显示末尾 4 位。
- 四个渠道都实现 `Channel`。
- 应用渠道优先。应用失败时记录原因，并尝试策略中的群机器人。
- 状态变化时更新已发送应用卡片；群机器人补发一条简短状态变更。
- 未绑定 IM 的用户仍可被群机器人 @，卡片操作提示先绑定。
- 回调必须校验签名，并把 IM 用户映射到平台用户。映射失败拒绝操作。
- 通知失败按 1s、2s、4s 重试 3 次，最终失败写入时间线。
- 提供 `POST /api/v1/channels/{id}/test`，返回明确成功或失败。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/crypto ./internal/notify ./internal/httpapi -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/notify internal/crypto internal/httpapi/channels.go internal/httpapi/callbacks.go
git commit -m "feat: add wecom and feishu notification channels"
```

---

### Task 11: 统计 API

**Files:**
- Create: `internal/stats/overview.go`
- Create: `internal/httpapi/stats.go`
- Test: `internal/stats/overview_test.go`

**Interfaces:**
- Consumes: `alerts`、`incidents`、`incident_events`
- Produces: `GET /api/v1/stats/overview?from=&to=&service_id=`

- [ ] **Step 1: Write the failing test**

```go
func TestNoiseReductionRatio(t *testing.T) {
	got := NoiseReduction(10, 4)
	if got != 0.6 {
		t.Fatalf("got %v", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/stats -count=1`
Expected: FAIL，`NoiseReduction` 未定义

- [ ] **Step 3: Write minimal implementation**

默认最近 7 天。返回：

- `alert_count`、`incident_count`、`noise_reduction = 1 - incident_count/alert_count`，`alert_count=0` 时为 0
- `mtta_seconds`：创建到首次认领，不含未认领
- `mttr_seconds`：创建到关闭，不含未关闭
- `ack_rate`、`escalate_rate`、`auto_resolve_rate`
- `top_fingerprints` 最多 10 条
- `user_stats`：每人认领数和平均处理时长

统计查询失败返回 500，不影响值班处理主路径。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/stats ./internal/httpapi -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/stats internal/httpapi/stats.go
git commit -m "feat: add oncall stats overview API"
```

---

### Task 12: 前端骨架、登录与信息架构

**Files:**
- Create: `web/package.json`
- Create: `web/vite.config.ts`
- Create: `web/src/main.tsx`
- Create: `web/src/app.tsx`
- Create: `web/src/pages/login.tsx`
- Create: `web/src/pages/desk.tsx`
- Create: `web/src/pages/incidents.tsx`
- Create: `web/src/pages/schedules.tsx`
- Create: `web/src/pages/stats.tsx`
- Create: `web/src/pages/settings.tsx`
- Test: `web/src/app.test.tsx`

**Interfaces:**
- Consumes: `POST /api/v1/login`
- Produces: 5 个一级入口：值班台、故障、排班、统计、设置。打开系统先进入值班台。

- [ ] **Step 1: Write the failing test**

```tsx
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { App } from "./app";

test("redirects anonymous user to login", () => {
  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );
  expect(screen.getByRole("heading", { name: "登录 Easy Oncall" })).toBeInTheDocument();
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd web && npm test -- --run src/app.test.tsx`
Expected: FAIL，应用尚未创建

- [ ] **Step 3: Write minimal implementation**

用当前 shadcn CLI 初始化 Vite + React + Tailwind v4。安装 React Router、TanStack Query、TanStack Table、cmdk、Recharts。

要求：

- 默认浅色，提供暗色切换。
- 数字、时长、时间使用等宽字体。
- P1/P2/P3 和未认领状态同时用颜色和文字表达。
- `⌘K` 打开命令面板。
- 空列表、加载失败、无权限都说明下一步做什么。

- [ ] **Step 4: Run test to verify it passes**

Run: `cd web && npm test -- --run src/app.test.tsx`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add web
git commit -m "feat: scaffold web app with login and navigation"
```

---

### Task 13: 值班台与故障处理界面

**Files:**
- Create: `web/src/features/incidents/list.tsx`
- Create: `web/src/features/incidents/drawer.tsx`
- Create: `web/src/features/incidents/desk-panels.tsx`
- Modify: `web/src/pages/desk.tsx`
- Modify: `web/src/pages/incidents.tsx`
- Test: `web/src/features/incidents/list.test.tsx`

**Interfaces:**
- Consumes: Incident 列表和动作 API
- Produces: 行内认领、延时、关闭；右侧抽屉详情；`A` 认领、`R` 关闭

- [ ] **Step 1: Write the failing test**

```tsx
test("acks incident from the row without opening drawer", async () => {
  render(<IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1" }]} />);
  await userEvent.click(screen.getByRole("button", { name: "认领" }));
  expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/ack", expect.anything());
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd web && npm test -- --run src/features/incidents/list.test.tsx`
Expected: FAIL

- [ ] **Step 3: Write minimal implementation**

- 值班台展示当前值班人、我的待办、即将升级、进行中故障。
- 故障列表高密度，聚合故障显示重复次数。
- 详情用右侧抽屉，含时间线、关联 Alert、评论、认领、转交、延时、关闭。
- 转交后，原处理人的待办立即消失。
- 手机宽度下可查看故障、认领、关闭。

- [ ] **Step 4: Run test to verify it passes**

Run: `cd web && npm test -- --run src/features/incidents/list.test.tsx`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add web/src/features/incidents web/src/pages/desk.tsx web/src/pages/incidents.tsx
git commit -m "feat: add oncall desk and incident handling UI"
```

---

### Task 14: 排班、统计与设置页

**Files:**
- Create: `web/src/features/schedules/week-timeline.tsx`
- Create: `web/src/features/settings/integrations.tsx`
- Create: `web/src/features/settings/channels.tsx`
- Modify: `web/src/pages/schedules.tsx`
- Modify: `web/src/pages/stats.tsx`
- Modify: `web/src/pages/settings.tsx`
- Test: `web/src/features/schedules/week-timeline.test.tsx`

**Interfaces:**
- Consumes: schedules、stats、settings API
- Produces: 周时间轴、临时覆盖、统计图、接入与渠道配置

- [ ] **Step 1: Write the failing test**

```tsx
test("renders current oncall on week timeline", () => {
  render(
    <WeekTimeline
      days={["2026-12-28"]}
      slots={[{ user: "alice", start: "2026-12-28T00:00:00+08:00", end: "2026-12-29T00:00:00+08:00" }]}
    />,
  );
  expect(screen.getByText("alice")).toBeInTheDocument();
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd web && npm test -- --run src/features/schedules/week-timeline.test.tsx`
Expected: FAIL

- [ ] **Step 3: Write minimal implementation**

- 排班页自绘周时间轴，点击某一段即可做临时覆盖。能看到当前值班和未来 14 天。
- 统计页用 Recharts，默认最近 7 天。
- 设置区与值班台分开。测试通知必须给出明确成功或失败反馈。
- 密钥只显示末尾 4 位。

- [ ] **Step 4: Run test to verify it passes**

Run: `cd web && npm test -- --run src/features/schedules/week-timeline.test.tsx`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add web/src/features/schedules web/src/features/settings web/src/pages
git commit -m "feat: add schedule, stats, and settings pages"
```

---

### Task 15: Compose 启动与第一期验收

**Files:**
- Create: `deploy/compose/api.Dockerfile`
- Create: `deploy/compose/worker.Dockerfile`
- Create: `deploy/compose/web.Dockerfile`
- Modify: `deploy/compose/docker-compose.yml`
- Modify: `README.md`
- Test: `scripts/phase1_accept.sh`

**Interfaces:**
- Consumes: api、worker、web、postgres
- Produces: `docker compose -f deploy/compose/docker-compose.yml up --build` 后可完成第一期验收路径

- [ ] **Step 1: Write the failing test**

`scripts/phase1_accept.sh`：

```bash
#!/usr/bin/env bash
set -euo pipefail
curl -fsS http://127.0.0.1:8080/healthz | grep -q ok
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash scripts/phase1_accept.sh`
Expected: FAIL，服务未启动

- [ ] **Step 3: Write minimal implementation**

compose 启动 `api`、`worker`、`web`、`postgres`。

`api` 提供 `GET /healthz` 返回 `ok`。

README 写明验收步骤：

1. 创建用户、服务、排班、升级策略和飞书或企微渠道。
2. 向 Alertmanager 接入点发送 firing，当前值班人在 IM 收到通知。
3. 重复 firing 不会刷出多条未关闭 Incident。
4. 5 分钟内无人认领会升级到下一级。
5. 可在 UI 或 IM 卡片上认领、延时、关闭。
6. 恢复事件能自动关闭未认领故障。
7. 值班台能看到待办，统计页能看到 MTTA/MTTR。
8. 故障列表可在行内认领，详情以右侧抽屉打开。
9. 桌面和手机宽度下都能完成认领和关闭。

- [ ] **Step 4: Run test to verify it passes**

Run: `docker compose -f deploy/compose/docker-compose.yml up --build -d && bash scripts/phase1_accept.sh`
Expected: PASS，输出包含 `ok`

- [ ] **Step 5: Commit**

```bash
git add deploy/compose README.md scripts/phase1_accept.sh
git commit -m "feat: ship compose stack for phase 1 acceptance"
```

---

## Spec Coverage

- 5.1 接入：Task 6、Task 8（手动创建 Incident）
- 5.2 降噪：Task 7
- 5.3 状态机：Task 8
- 5.4 排班升级：Task 4（团队）、Task 5、Task 9
- 5.5 企微飞书：Task 10
- 5.6 页面：Task 12、13、14
- 5.7 统计：Task 11、14
- 5.8 权限：Task 4
- 第 6 节架构与版本：Task 1、2、15
- 第 10 节错误处理：Task 6、8、9、10
- 第 11、12 节测试与验收：各任务测试 + Task 15
- 第二期、第三期不在本计划内。`monitors`、`probes` 表和 `internal/monitor` 只预留。

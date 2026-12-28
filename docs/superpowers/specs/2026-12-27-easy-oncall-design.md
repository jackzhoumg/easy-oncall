# Easy Oncall 设计文档

日期：2026-12-27  
状态：已批准  
范围：产品定位、分期、第一期值班闭环、后续拨测与 Operator/Terraform

## 1. 背景与目标

现有告警分散在多个群里，消息量大，值班人很难判断自己有没有漏看，也缺少统一的认领、升级和关闭过程。本项目要做一个精简、成熟、好用的 On-call 平台，同时作为可演示的开发作品。

目标：

- 把告警收口到一个值班台，按排班通知到人。
- 用去重、聚合、静默降低噪音。
- 未认领自动升级，避免漏看。
- 支持认领、转交、延时、关闭，形成处理闭环。
- 通知第一期只做企业微信和飞书，渠道做成插件，便于以后扩展。
- 后续补上内外网拨测，覆盖 Pingdom 的主干能力。
- 后续提供 Terraform Provider，以及 Kubernetes Operator/CRD；集群内支持 Service/Ingress 注解自动接入监控。

非目标（全程不做，除非以后单独立项）：

- 日志、指标、链路等可观测性存储与查询。
- 替代 Prometheus / 夜莺做规则计算。
- AI 根因分析、自动修复。
- 多租户计费、90 个通知渠道。
- 第一期不做电话、短信、钉钉、Slack。

## 2. 产品定位

Easy Oncall 是告警响应平台，外加后续的可用性拨测。它接收外部监控已经产生的告警，以及自己 Probe 产生的拨测结果，然后完成降噪、分派、通知、升级和处理。

分层关系：

| 层级 | 谁负责 | Easy Oncall 做什么 |
|---|---|---|
| 指标与规则 | Prometheus、夜莺、云监控 | 接收它们的告警 |
| 可用性拨测 | 本平台 Probe | 第二期自建 |
| 值班响应 | 本平台 | 排班、升级、IM 闭环、统计 |

对标取舍：

- 学 GoAlert / PagerDuty 的排班、认领、升级。
- 学睿象云 / FlashDuty 的去重、升级和企微/飞书卡片处理。
- 学 Uptime Kuma 的拨测易用性，但探测必须支持内网 Probe 和外网 Probe。
- 学 OneUptime 的 Probe 出站模型和 Terraform 管理，不学它的全家桶体积。
- 学 Prometheus Operator：完整配置用 CRD，简单接入用注解自动发现。

## 3. 分期

每一期都要能单独运行和演示。

### 第一期：值班闭环

接入 Webhook 与 Alertmanager，完成去重聚合、服务路由、排班、升级、企微/飞书通知与卡片处理、值班台和基础统计。

### 第二期：内外网拨测

Probe、HTTP/TCP/Ping/DNS/证书/Heartbeat、多点判定、可用率曲线、简单状态页。Monitor 可在 UI 创建。

### 第三期：平台化

Terraform Provider、Operator/CRD、Service/Ingress 注解自动发现、抑制规则、知识库推荐、周报。

第一期必须实现通知渠道插件接口。Monitor、Probe 只预留数据表和包目录，不实现拨测业务。

## 4. 核心对象

- **User**：平台用户，绑定企业微信 userid、飞书 open_id。
- **Team**：团队，可包含多名用户。
- **Service**：业务服务，是路由、统计和故障归属的基本单位。
- **Integration**：告警接入点，持有独立密钥。第一期类型为 `webhook`、`alertmanager`。
- **Alert**：一次标准化后的机器事件。
- **Incident**：值班人处理的故障工单，由一条或多条 Alert 聚合而成。
- **Schedule**：排班。
- **EscalationPolicy**：升级策略。
- **NotificationChannel**：通知渠道。第一期类型为 `wecom_bot`、`wecom_app`、`feishu_bot`、`feishu_app`。
- **Silence**：静默规则。第一期支持按标签、服务、时间窗口静默。
- **Monitor / Probe**：第二期对象。Monitor 描述检查什么，Probe 描述从哪里检查。

Alert 与 Incident 必须分开。Alert 保留原始事件，Incident 面向人。

## 5. 第一期功能

### 5.1 告警接入

入口：

1. `POST /api/v1/integrations/{key}/webhook`  
   通用 JSON。必填：`title`、`severity`、`status`。`status` 只能是 `firing` 或 `resolved`。可选：`fingerprint`、`service`、`labels`、`annotations`、`event_id`、`starts_at`。
2. `POST /api/v1/integrations/{key}/alertmanager`  
   接收 Alertmanager webhook。用 Alertmanager 的 `fingerprint`；没有则用 `service + alertname + 排序后的 labels` 生成。
3. 控制台手动创建 Incident。手动故障没有外部恢复事件，必须人工关闭。

接入规则：

- 每个 Integration 一把密钥。优先使用 `Authorization: Bearer`。Alertmanager 等只能配 URL 的来源，允许把密钥放在 path 里。
- `severity` 归一成 `P1`、`P2`、`P3`。无法识别时记为 `P3`。
- `service` 优先取 payload 字段，其次取 label `service`，再次取 Integration 默认服务。仍没有则进入系统内置服务 `unrouted`。`unrouted` 在首次启动时自动创建，绑定一条只通知 admin 的升级策略。
- 同一 Integration 下，相同 `event_id` 重复投递直接返回成功，不新建 Alert。
- 接入成功只表示已收下，后续聚合和通知异步完成。接口在 1 秒内返回。

### 5.2 降噪

按下面顺序处理，全部用规则，不做模型。

1. **静默**：命中 Silence 的 Alert 入库，Incident 状态为 `Suppressed`，不通知。
2. **去重**：同一服务下，相同 `fingerprint` 且 Incident 未关闭时，只更新次数、最后出现时间和最新内容，不新建 Incident。
3. **聚合**：同一服务下，`alertname` 相同的 firing 告警，在窗口期内进入同一个未关闭 Incident。没有 `alertname` 时，改用相同 fingerprint。窗口时长可在服务上配置，默认 5 分钟。
4. **风暴保护**：同一服务 1 分钟内新建 Incident 超过 20 个时，后续告警并入一条「告警风暴」Incident，并通知该服务当前升级策略的第一级。
5. **恢复**：收到 `resolved` 后，对应 Alert 标记恢复。Incident 下全部 Alert 都恢复时：
   - Incident 仍为 `Triggered`：自动变为 `Resolved`，原因记为 `auto_resolved`。
   - Incident 为 `Acknowledged` 或 `Snoozed`：只标记 `monitor_recovered=true`，等人确认关闭。

第一期不做跨规则抑制。抑制放到第三期。

fingerprint 生成规则必须稳定：

- 有显式 `fingerprint` 时直接用。
- 否则用 `service + title + 排序后的 labels` 做 SHA256。
- labels 里的 `pod`、`instance` 默认参与 fingerprint。服务可配置忽略某些 label，避免同一故障因实例名不同拆成多条。

### 5.3 Incident 状态机

状态固定为 5 个，第一期不允许自定义状态名。

| 状态 | 含义 |
|---|---|
| `Triggered` | 已触发，等待认领 |
| `Acknowledged` | 已认领 |
| `Snoozed` | 已延时 |
| `Resolved` | 已关闭 |
| `Suppressed` | 被静默，只记录 |

允许的动作：

- 认领：`Triggered` → `Acknowledged`。记录认领人，取消未执行的未认领升级任务，启动认领后超时计时。
- 取消认领：`Acknowledged` → `Triggered`。重新从升级策略第一级开始计时。
- 延时：仅 `Acknowledged` 可延时，进入 `Snoozed`。可选 15、30、60 分钟，最长 24 小时。到期仍未关闭则回到 `Triggered`，并通知当时的当前值班人。
- 转交：保持当前状态，更换处理人，写时间线。转交给排班时，处理人变为该排班此刻的值班人。
- 关闭：`Triggered`、`Acknowledged`、`Snoozed` → `Resolved`。取消全部未执行升级和延时任务。
- 重开：`Resolved` 后 24 小时内，相同 fingerprint 再次 firing，则重开原 Incident，回到 `Triggered`。超过 24 小时则新建 Incident。
- 静默解除：`Suppressed` 在静默结束后若仍在 firing，转为 `Triggered` 并开始通知。

所有动作写入 Incident 时间线，包含操作者、来源（UI / 企微 / 飞书 / 系统）和时间。

### 5.4 服务、路由、排班、升级

每个 Service 绑定一条 EscalationPolicy。告警进入服务后，按该策略通知。

排班：

- 支持按天、按周、按 N 小时轮转。
- 一个 Schedule 同一时刻只产生一名主值班人。需要双人值班时，把第二人配在升级策略同一级，作为固定用户。
- 支持临时覆盖：指定时间段替换值班人。历史覆盖只读。
- 页面提供周视图和月视图，能看到当前值班和未来 14 天。
- 时区固定为 `Asia/Shanghai`。第一期不做多时区。

升级策略：

- 至少 1 级，建议 3 级：主值班排班 → 备班或 Team → 负责人。
- 每一级可配置等待时间，默认第一级 5 分钟未认领后升到下一级。
- 第一级在 Incident 进入 `Triggered` 时立即通知。
- 认领后超时默认 30 分钟，先再次通知认领人；再过 15 分钟仍未关闭，则通知策略最后一级。
- 最后一级通知后若仍无人认领，默认再从第一级重跑 1 轮。这一轮结束后仍无人认领，Incident 保持 `Triggered`，值班台标红为「无人认领」。
- 同一用户在一次通知批次中只发送一条消息。

通知对象类型：用户、团队、排班。团队表示通知团队内所有人。

### 5.5 企业微信与飞书

通知模块只依赖统一接口：

```text
Send(ctx, Message) error
Update(ctx, Message) error
ParseCallback(request) (Action, error)
```

第一期实现四个渠道：

| 渠道 | 用途 | 能力 |
|---|---|---|
| `wecom_bot` | 群机器人 | 发到群，按手机号或 userid @ 值班人 |
| `wecom_app` | 企业应用 | 私聊卡片，按钮认领、延时、关闭 |
| `feishu_bot` | 群机器人 | 发到群，按 open_id @ 值班人 |
| `feishu_app` | 企业应用 | 私聊和群卡片，按钮认领、延时、关闭，状态原地更新 |

发送策略：

- 升级策略可同时配置应用私聊和群通知。
- 应用渠道优先。应用发送失败时，记录失败原因，并尝试该策略里配置的群机器人作为后备。
- 故障状态变化时更新已发送的应用卡片；群机器人补发一条简短状态变更，避免旧消息误导。
- 用户必须绑定对应 IM 身份后，才能收到应用私聊，也才能在卡片上操作。未绑定用户仍可被群机器人 @，但卡片操作会提示先绑定。
- 卡片回调必须校验签名，并把 IM 用户映射到平台用户。映射失败则拒绝操作。
- 通知失败按 3 次指数退避重试，最终失败写入时间线。

第一期不做一键拉作战室，不做 IM 里的 AI 问答。

### 5.6 页面与交互

信息架构固定为 5 个一级入口：

1. **值班台**：当前值班人、我的待办、即将升级、进行中故障。
2. **故障**：高密度列表，右侧抽屉看详情。详情含时间线、关联 Alert、评论、认领、转交、延时、关闭。
3. **排班**：周时间轴、临时覆盖、升级策略。
4. **统计**：见 5.7。
5. **设置**：接入、服务与路由、通知渠道、用户绑定、静默。

交互要求：

- 打开系统先进入值班台。待认领和即将升级必须一眼能看到。
- 故障列表行内可直接认领、延时、关闭，不必先进入详情。
- 详情用右侧抽屉，处理完回到原列表位置。
- 列表支持按服务、级别、状态筛选。聚合故障显示重复次数。
- 转交后，原处理人的待办立即消失。
- 排班页用周时间轴，点击某一段即可做临时覆盖。当前值班人固定显示在值班台顶部。
- `⌘K` 打开命令面板，可搜索故障并跳转。支持 `A` 认领、`R` 关闭。
- 默认浅色，提供暗色切换。P1/P2/P3 和未认领状态同时用颜色和文字表达。
- 数字、时长、时间使用等宽字体。
- 空列表、加载失败、无权限都说明下一步做什么。
- 手机宽度下可查看故障、认领、关闭。排班编辑和接入配置以桌面为主。
- 设置区与值班台分开，测试通知必须给出明确成功或失败反馈。

登录第一期用本地账号密码。管理员创建用户。不做 SSO。

### 5.7 统计

默认看最近 7 天，可改时间范围，可按服务过滤。

- 原始 Alert 数、Incident 数、降噪比 = 1 - Incident 数 / Alert 数。
- MTTA：创建到首次认领的平均时间，不含未认领故障。
- MTTR：创建到关闭的平均时间，不含未关闭故障。
- 认领率、升级率、自动关闭率。
- 最吵的 10 个 fingerprint。
- 每人认领数和平均处理时长。

### 5.8 权限

第一期两个角色：

- `admin`：配置接入、服务、排班、渠道、用户。
- `member`：看值班台和故障，处理故障，看统计。

处理故障不限制必须是当前值班人，但时间线要记下实际操作者。

## 6. 第一期架构

语言与组件：

- 后端 Go。
- 存储 PostgreSQL。
- 前端：React 19 + TypeScript + Vite，Tailwind CSS + shadcn/ui，TanStack Query，TanStack Table，React Router，cmdk，Recharts。
- 前端构建为静态文件，由 Go 或 Nginx 托管。第一期不做 Next.js、Zustand、FullCalendar、ECharts。
- 排班页自绘周时间轴。统计图用 Recharts。
- 所有运行时和依赖使用当前稳定版，版本基线见第 6.1 节。
- `docker compose` 启动 `api`、`worker`、`web`、`postgres`。

进程职责：

- **api**：登录、配置、查询、接入、IM 回调、人工操作。
- **worker**：聚合、升级计时、延时到期、通知发送与重试、统计汇总。

关键实现约束：

- 接入、回调、关闭、认领都要幂等。
- 升级和延时用数据库任务表，不靠进程内定时器。worker 重启后能继续扫到到期任务。
- 认领、关闭、延时在同一事务里改状态并取消旧任务。
- Incident 状态变更用乐观锁，避免卡片和控制台同时操作互相覆盖。
- 所有通知、升级、自动关闭都写时间线。
- 配置项里的密钥加密存储，页面只显示末尾 4 位。

建议目录：

```text
cmd/api
cmd/worker
internal/ingest
internal/alert
internal/incident
internal/schedule
internal/escalate
internal/notify
internal/notify/wecom
internal/notify/feishu
internal/stats
internal/store
web/
  src/pages
  src/components
  src/features/incidents
  src/features/schedules
  src/features/settings
deploy/compose
```

第二期增加 `cmd/probe`、`internal/monitor`。第三期增加 `provider/`、`operator/`。

### 6.1 版本策略

目标：开工时就站在当前稳定主版本上，避免上线后很快被迫做大版本升级。

规则：

- 只用官方稳定版。不用 alpha、beta、rc、nightly、canary。
- 新项目直接用当前主版本，不用已经进入维护末期的旧主版本。
- 主版本锁定，补丁版本跟随该主版本的最新稳定补丁。
- 前端依赖写入 lockfile，Go 依赖写入 `go.mod` / `go.sum`。
- 镜像标签固定到具体版本，例如 `postgres:19.0`，不用 `latest`。
- 第一期开工当天再核对一次补丁号；若官方已发布更新的稳定补丁，以开工当天为准。
- 大版本升级单独立项，不和业务功能混在一次改动里。

2026-12-28 基线：

| 组件 | 基线版本 | 说明 |
|---|---|---|
| Go | 1.27.5 | 当前稳定版。不用 1.28 rc |
| PostgreSQL | 19.x | 当前主版本，支持到 2031-11。镜像固定 `postgres:19` 的最新稳定补丁 |
| Node.js | 26 LTS | 当前 Active LTS。前端构建使用，不用 Node 27 Alpha |
| React | 19.3.x | 当前稳定线 |
| TypeScript | 7.1.x | 当前稳定版 |
| Vite | 8.4.x | 当前稳定版 |
| Tailwind CSS | 4.3.x | 使用 v4 的 Vite 插件，不用 v3 配置方式 |
| shadcn/ui CLI | 4.24.x | 按当前 CLI 初始化 |
| TanStack Query | 5.x | 当前稳定线 |
| TanStack Table | 9.x | 当前稳定线 |
| React Router | 8.x | 当前稳定线 |
| Recharts | 3.x | 当前稳定线 |
| cmdk | 1.1.x | 当前稳定版 |
| pgx | 5.14.x | PostgreSQL 驱动 |
| sqlc | 1.32.x | SQL 代码生成 |
| golang-migrate | 4.20.x | 数据库迁移 |

第三期再引入时，同样取当时最新稳定版：

- Kubebuilder 4.x
- controller-runtime 0.25.x
- Terraform Plugin Framework 1.19.x

## 7. 第二期：内外网拨测

控制面管理 Monitor，Probe 执行检查并上报。Probe 只出站连接控制面，内网不需要开放入口。

Probe 类型：

- `internal`：部署在集群或机房，允许探测私网地址。
- `external`：部署在有公网出口的位置，默认拒绝 RFC1918 地址。

Monitor 类型：

- HTTP/HTTPS：状态码、关键字、JSON Path、响应时间、TLS 校验。
- TCP
- ICMP Ping
- DNS
- SSL 证书到期，提前 14/7/3/1 天产生告警。
- Heartbeat：外部任务定期打卡，超时未打卡则 firing。

判定：

- 默认连续失败 3 次才 firing，连续成功 2 次才 resolved。
- 一个 Monitor 可绑定多个 Probe。全部失败记为全局故障；部分失败记为局部故障，级别低一级。
- Probe 超过 3 分钟无心跳，平台产生一条 Probe 失联 Incident。
- 检查结果保留 30 天，页面展示可用率和延迟曲线。

状态页：每个状态页选择一组 Monitor，展示当前状态和近 90 天事件。第一期和第二期都不做订阅邮件。

第二期仍不做浏览器事务拨测、页面速度瀑布图和 RUM。

## 8. 第三期：Terraform、Operator、注解自动发现

平台 API 是唯一写入口。UI、Terraform、Operator 都调用同一套 API。

### 8.1 Terraform

Provider 名称：`easyoncall`。

资源：

- `easyoncall_service`
- `easyoncall_schedule`
- `easyoncall_escalation_policy`
- `easyoncall_integration`
- `easyoncall_notification_channel`
- `easyoncall_silence`
- `easyoncall_monitor`

排班、升级策略、通知渠道以 Terraform 和 UI 为主，不做成 CRD。这些是组织配置，不绑定某一个集群。

### 8.2 CRD

API Group：`oncall.easy.dev/v1alpha1`。

只做 4 个 CRD：

- `Probe`：声明探测点身份、内外网属性、是否允许私网目标。
- `Monitor`：声明完整拨测配置。
- `Silence`：声明集群侧静默，同步到平台。
- `Heartbeat`：为集群内 Job/CronJob 提供打卡约定。第三期若时间不够可以延后，但 `Monitor` 与 `Probe` 必须做。

`Monitor` 示例：

```yaml
apiVersion: oncall.easy.dev/v1alpha1
kind: Monitor
metadata:
  name: checkout-api
  namespace: prod
spec:
  type: http
  interval: 30s
  timeout: 5s
  probes: ["in-cluster"]
  http:
    url: http://checkout.prod.svc:8080/healthz
    method: GET
    expectedStatus: [200]
  alert:
    service: checkout
    severity: P2
```

`Probe` 示例：

```yaml
apiVersion: oncall.easy.dev/v1alpha1
kind: Probe
metadata:
  name: in-cluster
spec:
  location: internal
  allowPrivateTargets: true
```

Operator 行为：

- 监听 CR，同步到平台 API。
- 把平台返回的 ID、最近状态、连续失败次数写回 `status`。
- CR 删除后，平台对应 Monitor 标记停用，不直接物理删除历史结果。
- Probe CR 就绪后，Operator 负责拉起对应 Probe Deployment，并维持心跳。

### 8.3 Service / Ingress 注解自动发现

自动发现只作为快捷入口，默认关闭，必须显式打开。完整能力仍以 Monitor CR 为准。

统一前缀：`oncall.easy.dev/`。

| 注解 | 含义 | 默认值 |
|---|---|---|
| `oncall.easy.dev/enabled` | 是否自动接入 | 无，必须为 `"true"` |
| `oncall.easy.dev/path` | HTTP 路径 | Service 为 `/healthz`，Ingress 为 `/` |
| `oncall.easy.dev/port` | 端口 | Service 取第一个 port；Ingress HTTP 为 80，HTTPS 为 443 |
| `oncall.easy.dev/scheme` | `http` 或 `https` | Service 为 `http`；Ingress 有 TLS 则为 `https` |
| `oncall.easy.dev/interval` | 检查间隔 | `30s` |
| `oncall.easy.dev/timeout` | 超时 | `5s` |
| `oncall.easy.dev/severity` | 告警级别 | `P2` |
| `oncall.easy.dev/service` | 归属业务服务 | 资源名 |
| `oncall.easy.dev/probes` | Probe 列表，逗号分隔 | Service 用名为 `in-cluster` 的 Probe；Ingress 用名为 `public` 的 Probe |
| `oncall.easy.dev/expect-status` | 期望状态码 | `200` |
| `oncall.easy.dev/keyword` | 响应体关键字 | 空 |

生成规则：

- 只处理带 `enabled: "true"` 的 Service 和 Ingress。
- Service 生成 1 个 HTTP Monitor，URL 为 `scheme://name.namespace.svc:port/path`。
- Ingress 按 host 生成 Monitor。一个 Ingress 有 3 个 host，就生成 3 个 Monitor。没有 host 的规则忽略。
- 同一应用同时给 Service 和 Ingress 打开注解时，生成两个 Monitor：一个走内网 Probe，一个走外网 Probe。这是内外网同时监控的默认做法。
- Operator 为每个自动发现目标创建一个带 ownerReference 的 Monitor CR，名称稳定，例如 `auto-svc-prod-checkout`、`auto-ing-prod-checkout-www-example-com`。
- 自动生成的 Monitor CR 带 label `oncall.easy.dev/discovered=true`。它的 spec 只由父资源注解计算，人工修改会在下次 reconcile 被覆盖。
- 若要自定义，把父资源注解改为 `enabled: "false"`，再手写 Monitor CR。
- 若同一目标已存在手写 Monitor CR，且 `spec.http.url` 相同，则不再生成自动 Monitor。手写 CR 优先。
- 删除注解、把 enabled 设为 false、或删除 Service/Ingress 后，对应自动 Monitor CR 被删除，平台 Monitor 停用。
- 自动发现只生成 HTTP Monitor。TCP、Ping、DNS、证书、Heartbeat 必须手写 Monitor CR 或走 UI/Terraform。

这样面试时可以讲清楚三条路径：注解负责低成本接入，CRD 负责完整声明式配置，Terraform 负责跨环境复制组织配置。

## 9. 数据与接口原则

- 外部系统只通过 Integration 密钥写入告警。
- 管理 API 需要登录态。
- IM 回调走独立路径，校验平台签名和 IM 签名。
- 列表接口分页，默认按更新时间倒序。
- 时间一律存 UTC，页面按 `Asia/Shanghai` 显示。
- 删除服务前必须先停用其 Integration，或把未关闭 Incident 全部关闭。

第一期主要 API：

- `POST /api/v1/login`
- `GET /api/v1/incidents`
- `GET /api/v1/incidents/{id}`
- `POST /api/v1/incidents/{id}/ack`
- `POST /api/v1/incidents/{id}/unack`
- `POST /api/v1/incidents/{id}/snooze`
- `POST /api/v1/incidents/{id}/reassign`
- `POST /api/v1/incidents/{id}/resolve`
- `POST /api/v1/incidents/{id}/comments`
- `CRUD /api/v1/services|schedules|escalation-policies|integrations|channels|silences|users`
- `GET /api/v1/stats/overview`
- `POST /api/v1/integrations/{key}/webhook`
- `POST /api/v1/integrations/{key}/alertmanager`
- `POST /api/v1/callbacks/wecom`
- `POST /api/v1/callbacks/feishu`

## 10. 错误处理

- 接入字段不合法返回 400，密钥错误返回 401。
- 找不到服务时不丢告警，进入 `unrouted`。若已配置管理员通知渠道，则通知 admin；未配置则只在值班台展示。
- 升级策略缺失或当前无人值班时，Incident 仍创建，状态保持 `Triggered`，值班台显示「无人可通知」。若已配置管理员通知渠道，则通知 admin；未配置则只在值班台展示。
- IM 发送失败不影响 Incident 创建。
- worker 处理失败要可重试，同一任务不能因为重试而重复升级。
- 统计查询失败不影响值班处理主路径。

## 11. 测试要点

第一期至少覆盖：

- Webhook / Alertmanager 接入、幂等、恢复。
- 去重、聚合窗口、风暴保护、静默。
- 状态机全部合法/非法转换。
- 未认领升级、认领后超时、延时到期、循环结束。
- 排班轮转和临时覆盖，覆盖边界时刻。
- 通知去重、失败重试、卡片回调认领。
- 权限：member 不能改排班。
- worker 重启后到期任务仍会执行。

第二期补 Probe 心跳、连续失败判定、内外网地址策略。第三期补 Terraform CRUD、Operator reconcile、注解生成与手写 CR 冲突。

## 12. 验收标准

第一期完成的标准：

- 用 compose 启动后，能创建用户、服务、排班、升级策略和飞书或企微渠道。
- 向 Alertmanager 接入点发送 firing 后，当前值班人在 IM 收到通知。
- 重复 firing 不会刷出多条未关闭 Incident。
- 5 分钟内无人认领会升级到下一级。
- 可在 UI 或 IM 卡片上认领、延时、关闭。
- 恢复事件能自动关闭未认领故障。
- 值班台能看到待办，统计页能看到 MTTA/MTTR。
- 故障列表可在行内认领，详情以右侧抽屉打开。
- 桌面和手机宽度下都能完成认领和关闭。

第二期完成的标准：内网 Probe 能检查 ClusterIP，外网 Probe 能检查公网 URL，证书到期能提前告警，Probe 失联能告警。

第三期完成的标准：能用 Terraform 创建服务和排班；能用 Monitor CR 创建拨测；给 Service/Ingress 打上注解后能自动出现 Monitor；删除注解后自动 Monitor 停用。

## 13. 已锁定的决策

- 先做值班闭环，再做拨测，再做 Terraform 与 Operator。
- 后端 Go，数据库 PostgreSQL。
- 前端使用 React 19 + TypeScript + Vite + Tailwind CSS + shadcn/ui + TanStack Query + TanStack Table + React Router + cmdk + Recharts。
- 技术栈使用当前稳定主版本，版本策略见第 6.1 节。不用预发布版本，不用 `latest` 镜像标签。
- 前端默认浅色，提供暗色切换。排班用自绘周时间轴。
- 通知第一期只做企业微信和飞书。
- Incident 状态固定 5 个。
- 时区固定 `Asia/Shanghai`。
- 自动发现默认关闭，必须显式注解打开。
- 注解只生成 HTTP Monitor；完整配置用手写 CRD。
- 手写 Monitor CR 优先于自动发现。
- 组织配置走 Terraform/UI，集群拨测走 CRD/注解。
- 平台 API 是 UI、Terraform、Operator 的唯一写入口。

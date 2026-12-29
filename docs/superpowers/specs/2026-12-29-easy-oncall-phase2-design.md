# Easy Oncall 第二期设计：内外网拨测

日期：2026-12-29  
状态：待用户审阅  
范围：第二期拨测。第三期 Terraform、Operator、注解自动发现不在本期实现。

## 1. 目标

在第一期值班闭环之上，补上可用性拨测。控制面管理 Monitor，Probe 从指定位置执行检查并上报。拨测失败后走现有 Alert → Incident → 排班升级 → 企微/飞书处理。

本期要同时做到：

- 业务集群内的 Service / ClusterIP 可检查。
- 公网 URL 可检查。
- 交互对标 Uptime Kuma 的列表与心跳条、Pingdom 的创建后先测试、OneUptime / Datadog / Grafana 的 private probe 出站模型。
- 设计保持灵活：以后加地域只需要再部署 Probe 并绑定到 Monitor。

非目标：

- 浏览器事务拨测、页面速度瀑布图、RUM。
- 多地域延迟对比。
- 状态页订阅邮件。
- Terraform Provider、Operator/CRD、Service/Ingress 注解自动发现。

## 2. 已锁定决策

- 先做第二期拨测，第三期随后。
- 导航新增一级入口「拨测」。
- 状态页默认仅登录可见，admin 可打开公开链接。
- admin 配置 Monitor / Probe / 状态页；member 只读，并可从故障跳回 Monitor。
- Probe 是独立进程，只出站连接控制面。
- 控制面旁边默认部署 Probe `control-plane`，类型 `external`，负责公网 URL，以及控制面所在网络能直接访问的目标。
- 哪个业务集群要查 Service / ClusterIP，就在那个集群部署 `internal` Probe。
- 控制面 Probe 不负责其他业务集群的 ClusterIP。
- Probe 类型给出默认私网策略；真正是否允许私网，以 `allow_private_targets` 为准。

## 3. 架构

进程：

- **api**：登录、Monitor / Probe / 状态页配置与查询、Probe 注册与拉任务、结果上报、Heartbeat 打卡、公开状态页只读接口。
- **worker**：汇总各 Probe 结果，做连续失败/成功判定，创建或恢复 Incident，检查 Probe 失联，清理 30 天前结果。
- **probe**：拉取分配给自己的 Monitor，按间隔执行检查，上报结果和心跳。
- **web**：拨测控制台。
- **postgres**：继续作为唯一存储。

数据流：

1. admin 创建 Probe，平台生成一次性注册令牌。
2. Probe 用令牌注册，换取长期凭证。
3. admin 创建 Monitor，选择类型、目标、Service、级别、Probe 列表。
4. Probe 定期拉取自己的任务并执行。
5. api 收下结果。worker 按 Monitor 聚合各 Probe 结果并判定。
6. 达到 firing 条件后写入 Alert，进入第一期降噪和值班闭环。
7. 达到 resolved 条件后发送恢复事件。

Probe 控制通道只出站。业务集群不必为拨测开放入口。  
平台 API 仍是唯一写入口。

## 4. 部署模型

| Probe | 类型 | 允许私网 | 放置位置 | 默认职责 |
|---|---|---|---|---|
| `control-plane` | `external` | 是 | 与 api/worker 同网络，compose 默认拉起 | 公网 URL、控制面本网络目标 |
| 集群 Probe，例如 `eks-prod` | `internal` | 是 | 该业务集群内 | 该集群 Service / ClusterIP |
| 以后的地域 Probe | `external` | 否 | 对应地域的公网位置 | 从该地域检查公网 URL |

规则：

- 公网 Monitor 默认绑定 `control-plane`。
- 集群内 Service Monitor 必须绑定该集群 Probe。
- 一个 Monitor 可绑定多个 Probe。以后加地域时新增 Probe 并加入绑定列表。
- `internal` 默认 `allow_private_targets=true`。`external` 默认 `allow_private_targets=false`。
- compose / 控制面网络里的 `control-plane` 必须把 `allow_private_targets` 设为 true。否则它查不了 compose 服务名解析出的内网地址，也无法检查控制面本网络目标。它仍按 `external` 标识，表示这是控制面默认探测点，不是业务集群内 Probe。
- `allow_private_targets=false` 时拒绝 RFC1918、CGNAT、IPv6 ULA 目标。
- 所有 Probe 都拒绝 loopback、未指定地址、link-local、组播和云 metadata 地址。

本地 compose 第二期增加 `probe` 服务。compose 必须提供 `EASYONCALL_PROBE_REGISTER_TOKEN`。api 首次启动时若不存在名为 `control-plane` 的 Probe，则用该令牌自动创建：类型 `external`，`allow_private_targets=true`。probe 容器用同一令牌注册。集群 Probe 用同一镜像，配置控制面 URL 和页面上一次性显示的注册令牌。

## 5. 对象

- **Probe**：探测点。有名称、类型、是否允许私网目标、最近心跳、在线状态。
- **Monitor**：一项检查。有类型、目标 spec、间隔、超时、连续失败/成功阈值、绑定 Service、级别、Probe 列表、启用状态。
- **CheckResult**：某 Probe 对某 Monitor 的一次检查结果。
- **Heartbeat**：外部任务按 Monitor 打卡密钥上报存活。
- **StatusPage**：一组 Monitor 的状态展示。可选择公开。

Monitor 与 Probe 是多对多。Heartbeat 类型不绑定 Probe。

## 6. Monitor 类型

所有类型共用：名称、Service、级别、间隔、超时、失败阈值、恢复阈值、启用状态。默认间隔 30 秒，超时 5 秒，连续失败 3 次，连续成功 2 次。

### 6.1 HTTP/HTTPS

字段：URL、method、headers、body、期望状态码列表、关键字、关键字是否必须不存在、JSON Path 与期望值、超时、是否校验证书、响应时间阈值。

默认 method 为 `GET`，默认期望状态码为 `200-299`，默认校验 TLS。  
HTTPS 可附带证书到期检查。

### 6.2 TCP

字段：host、port、超时。能建立 TCP 连接即为成功。

### 6.3 ICMP Ping

字段：host、超时。  
Probe 容器需要 `NET_RAW`。部署文档必须写明。无权限时该次检查失败，原因写 `permission_denied`。

### 6.4 DNS

字段：name、record type、期望值列表、超时。使用 Probe 所在环境的系统 DNS。期望值列表为空时，只要查询成功即判定成功；列表非空时，任一期望值出现在答案中即为成功。

### 6.5 SSL 证书

可挂在 HTTPS Monitor 上，也可单独检查 host:port。提前 14/7/3/1 天产生告警。证书已过期视为检查失败。

证书临期使用独立 fingerprint `monitor:{monitor_id}:cert`，默认级别 P3。同一到期日的同一剩余天数只告警一次。证书恢复到 14 天以上，或 Monitor 暂停/删除后，发送该 fingerprint 的 resolved。  
证书过期或 HTTPS 检查失败，走 Monitor 主 fingerprint `monitor:{monitor_id}`。

### 6.6 Heartbeat

平台为 Monitor 生成打卡 URL 和密钥，页面只完整显示一次。任务成功后 `POST /api/v1/heartbeats/{token}`。对标 Uptime Kuma Push。

Heartbeat 不经过 Probe。worker 按最后打卡时间判定：超过 `interval_seconds` 仍未打卡，记为一次失败；连续失败达到阈值后 firing。创建后若从未打卡，从创建时间开始计算。宽限期等于该 Monitor 的 `interval_seconds`，不再另配字段。

## 7. 判定

默认值：

- 间隔 30 秒
- 超时 5 秒
- 连续失败 3 次 firing
- 连续成功 2 次 resolved

每个 `(monitor, probe)` 独立累计连续失败和连续成功。Monitor 的全局状态再按下面规则聚合。

多 Probe：

- 全部已绑定且在线的 Probe 都判定失败：全局故障，使用 Monitor 配置的级别。
- 部分失败：局部故障，级别降一级。P1→P2，P2→P3，P3 仍为 P3。
- 失联 Probe 不参与“全部失败/部分失败”的分母。
- 若全部绑定 Probe 都失联，只产生 Probe 失联 Incident，不把 Monitor 误判为业务全局故障。

其他：

- 暂停的 Monitor 将 `enabled` 设为 false，不检查、不新建故障。恢复后重新计数。
- 「立即测试」只返回本次结果，不改变连续失败计数，不建故障。
- 已保存 Monitor 的立即测试：控制面把一次即时任务交给一个已绑定且在线的 Probe，同步等待结果，最长等待该 Monitor 的超时加 2 秒。
- 创建未保存时的测试：使用表单里选中的第一个 Probe。
- Heartbeat 的测试只检查最近一次打卡是否仍在间隔内。
- 检查结果保留 30 天。
- 页面展示当前状态、可用率、延迟曲线、心跳条。

## 8. 接入值班闭环

- Monitor 必须绑定一个 Service 和级别。
- firing 时写入 Alert：`fingerprint=monitor:{monitor_id}`，`status=firing`，标题含 Monitor 名称和失败原因。
- resolved 时写入同一 fingerprint 的 `resolved`。
- 后续去重、静默、升级、通知、认领全部复用第一期。
- 拨测故障出现在值班台和故障列表。故障详情提供跳回 Monitor。
- Probe 超过 3 分钟无心跳：平台创建 Probe 失联 Incident，fingerprint 为 `probe:{probe_id}`，归属系统服务 `probe-system`。`probe-system` 在首次启动时创建，绑定内置 admin-only 升级策略。Probe 恢复心跳后，发送该 fingerprint 的 resolved。

## 9. 页面与交互

一级导航：

1. 值班台
2. 故障
3. 拨测
4. 排班
5. 统计
6. 设置

拨测页三个子页：Monitor、Probe、状态页。

Monitor 列表：

- 列：名称、类型、状态、最近延迟、心跳条、服务。
- 筛选：状态、类型、服务。
- 行内：暂停、恢复、立即检查。
- 点击行打开右侧抽屉：心跳条、可用率、延迟曲线、各 Probe 最近结果、关联故障。
- 创建分步：类型 → 目标 → Probe 与服务。保存前可测试一次。

Probe 列表：

- 列：名称、类型、最近心跳、在线状态、绑定 Monitor 数。
- 创建后一次性显示注册令牌和安装命令。
- 超过 3 分钟无心跳标红。

状态页：

- 默认仅登录可见。
- admin 可打开公开链接。slug 使用不可猜测的随机串。
- 展示当前状态、近 90 天事件、心跳条。
- 公开页只返回 Monitor 名称、当前状态、心跳条和事件，不返回 URL、Header、密钥和 Probe 凭证。
- 不做订阅邮件。

命令面板可搜索 Monitor 名称并跳转。  
默认浅色，保留暗色切换。空列表、加载失败、无权限都说明下一步。  
手机宽度可查看 Monitor 状态和故障；创建和 Probe 安装以桌面为主。

## 10. 权限

- `admin`：创建、修改、暂停、删除 Monitor / Probe / 状态页；查看一次性令牌。
- 删除 Monitor 后停止检查并解除 Probe 绑定；历史结果仍保留到 30 天清理。已有未关闭 Incident 不自动删除，只停止新的拨测事件。
- `member`：查看拨测列表、详情、内部状态页；处理拨测产生的故障。
- 公开状态页：无需登录，只读。

## 11. 数据

在现有预留表上扩展，不另起一套库。

`probes` 已有 `name`、`location`、`allow_private_targets`。增加：

- `status`：`pending` / `online` / `offline`
- `last_heartbeat_at`
- `updated_at`

`monitors` 已有 `name`、`type`、`enabled`、`spec`。增加：

- `service_id`
- `severity`
- `interval_seconds`
- `timeout_seconds`
- `fail_threshold`
- `recover_threshold`
- `heartbeat_token_hash`，仅 Heartbeat 类型使用
- `updated_at`

新增表：

- `probe_credentials(probe_id, register_token_hash, credential_hash, registered_at)`
- `monitor_probes(monitor_id, probe_id)`
- `monitor_results(id, monitor_id, probe_id, ok, latency_ms, error, detail jsonb, checked_at)`
- `heartbeats(id, monitor_id, received_at)`
- `status_pages(id, name, slug, public, created_at, updated_at)`
- `status_page_monitors(status_page_id, monitor_id)`

`monitor_results` 对 `(monitor_id, probe_id, checked_at)` 建唯一约束，保证上报幂等。  
结果按 `checked_at` 建索引，清理任务删除 30 天前数据。  
`status_pages.slug` 唯一。

## 12. API

管理接口需要登录。写操作需要 admin。

- `GET/POST /api/v1/monitors`。创建 Heartbeat Monitor 时，响应里一次性返回打卡 URL 和 token。
- `GET/PUT/DELETE /api/v1/monitors/{id}`
- `POST /api/v1/monitors/{id}/pause`
- `POST /api/v1/monitors/{id}/resume`
- `POST /api/v1/monitors/{id}/test`
- `POST /api/v1/monitors/preview-test`：创建前测试，提交草稿 spec 和 probe_id
- `GET /api/v1/monitors/{id}/results`
- `GET/POST /api/v1/probes`。创建 Probe 时，响应里一次性返回注册令牌和安装命令。
- `GET/PUT/DELETE /api/v1/probes/{id}`
- `GET/POST /api/v1/status-pages`
- `GET/PUT/DELETE /api/v1/status-pages/{id}`

Probe 接口使用 Probe 凭证，不走用户会话：

- `POST /api/v1/probes/register`：一次性令牌换长期凭证
- `GET /api/v1/probes/jobs`：拉取分配给自己的 Monitor
- `POST /api/v1/probes/results`：上报检查结果
- `POST /api/v1/probes/heartbeat`：心跳

Heartbeat：

- `POST /api/v1/heartbeats/{token}`

公开状态页：

- `GET /api/v1/public/status-pages/{slug}`

未公开的状态页不走该公开接口。登录用户通过 `GET /api/v1/status-pages/{id}` 查看。  
列表接口分页。时间存 UTC，页面按 `Asia/Shanghai` 显示。

## 13. 错误处理

- 用户未登录返回 401，member 写配置返回 403。
- Probe 凭证无效返回 401。
- 注册令牌只能使用一次。
- `allow_private_targets=false` 的 Probe 检查私网目标时，该次结果记失败，错误为 `private_target_denied`。
- 单次失败不建故障。
- 一个 Probe 失联不影响其他 Probe 对同一 Monitor 的判定。
- 结果上报失败由 Probe 重试；重复上报同一结果视为成功。
- 公开 slug 不存在，或状态页未公开，返回 404。
- 立即测试时若没有在线 Probe，返回 409，并说明先让 Probe 上线。

## 14. 测试要点

- Probe 注册、令牌一次性、凭证鉴权。
- `allow_private_targets` 地址策略，含 metadata 拒绝。
- HTTP/TCP/DNS/证书/Heartbeat 的成功与失败。
- 连续失败 3 次才 firing，连续成功 2 次才 resolved。
- 多 Probe 全局失败与部分失败降级。
- 立即测试不改变计数、不建故障。
- 暂停后不再检查。
- Probe 失联 3 分钟产生 Incident，恢复心跳后恢复。
- 拨测 Alert 进入现有 Incident 闭环。
- member 不能改 Monitor。
- 状态页默认需登录，公开后凭 slug 可读。
- 结果 30 天清理。

ICMP 在无 `NET_RAW` 的测试环境可只测权限失败路径。

## 15. 验收标准

- compose 启动后包含控制面 Probe `control-plane`。
- 控制面 Probe 能检查公网 URL。
- 能再启动一个 internal Probe，检查 ClusterIP 或 compose 内服务。
- 连续失败后值班台出现故障，并能认领、关闭。
- 目标恢复后，未认领故障自动关闭；已认领故障标记监控已恢复。
- 证书临期能产生告警。
- 停掉 Probe 3 分钟后出现失联故障。
- 状态页默认登录可见；打开公开链接后可不登录查看。
- 拨测页在桌面可完成创建、测试、暂停；列表能看到心跳条和当前状态。

## 16. 与第一期文档的关系

第一期设计文档继续有效。本文只补充第二期。第三期仍按第一期文档第 8 节实施，但必须建立在本期 Monitor / Probe API 之上。

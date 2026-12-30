# Easy Oncall

[![CI](https://github.com/jackzhoumg/easy-oncall/actions/workflows/ci.yml/badge.svg)](https://github.com/jackzhoumg/easy-oncall/actions/workflows/ci.yml)
[![Images](https://github.com/jackzhoumg/easy-oncall/actions/workflows/images.yml/badge.svg)](https://github.com/jackzhoumg/easy-oncall/actions/workflows/images.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

值班与告警响应服务。第一期提供值班闭环；第二期增加内外网拨测、Monitor、Probe 和状态页；第三期提供 Terraform Provider、Operator/CRD 和 Service/Ingress 注解自动发现。

这是一个面向公开使用的开源项目，许可证为 [Apache-2.0](LICENSE)。

## 环境要求

- Go 1.27.5
- Node 26.15.1
- Docker

## 本地依赖

启动 PostgreSQL：

```bash
make db-up
```

然后设置环境变量：

- `EASYONCALL_DATABASE_URL`：数据库连接串
- `EASYONCALL_MASTER_KEY`：32 字节主密钥

可选：

- `EASYONCALL_HTTP_ADDR`：HTTP 监听地址，默认 `:8080`
- `EASYONCALL_SESSION_COOKIE`：会话 Cookie 名，默认 `easy_oncall_session`
- `EASYONCALL_BOOTSTRAP_ADMIN_PASSWORD`：库中尚无 admin 时用于创建管理员
- `EASYONCALL_API_TOKEN`：启动时登记成 admin 的机器令牌，供 Terraform 和 Operator 使用

## Compose 启动

构建并启动 `api`、`worker`、`probe`、`web`、`postgres`：

```bash
docker compose -f deploy/compose/docker-compose.yml up --build
```

启动后：

- API：`http://127.0.0.1:8080`，`GET /healthz` 返回 `ok`
- Web：`http://127.0.0.1:8081`，同源代理 `/api` 到 api 服务
- 本地演示登录：用户名 `admin`，密码 `admin-pass`

Compose 会注入 `EASYONCALL_DATABASE_URL`、32 字节 `EASYONCALL_MASTER_KEY`，并在尚无管理员时用 `EASYONCALL_BOOTSTRAP_ADMIN_PASSWORD=admin-pass` 创建 `admin`。

## 第一期验收

Compose 启动后，按下列步骤验收：

1. 创建用户、服务、排班、升级策略和飞书或企微渠道。
2. 向 Alertmanager 接入点发送 firing，当前值班人在 IM 收到通知。
3. 重复 firing 不会刷出多条未关闭 Incident。
4. 5 分钟内无人认领会升级到下一级。
5. 可在 UI 或 IM 卡片上认领、延时、关闭。
6. 恢复事件能自动关闭未认领故障。
7. 值班台能看到待办，统计页能看到 MTTA/MTTR。
8. 故障列表可在行内认领，详情以右侧抽屉打开。
9. 桌面和手机宽度下都能完成认领和关闭。

接入与回调：

- 在设置 → 接入创建 Alertmanager 接入点。一次性密钥只在创建成功后的提示里显示一次，列表之后只显示末尾 4 位。
- Alertmanager 把 webhook 配成 `POST /api/v1/alertmanager`，并用 `Authorization: Bearer {key}` 或 `http_config.authorization.credentials_file` 带上接入密钥。只能配 URL 时，仍可用 `POST /api/v1/integrations/{key}/alertmanager`。
- 通用 JSON 接入：`POST /api/v1/webhook` 加 Bearer，或 `POST /api/v1/integrations/{key}/webhook`。
- 企微应用回调：`POST /api/v1/callbacks/wecom?platform_token={platform_token}`。
- 飞书应用回调：`POST /api/v1/callbacks/feishu?platform_token={platform_token}`。
- 管理员登录后打开 **设置 → 通知渠道**，复制页面上带真实 `platform_token` 的完整回调 URL。也可以用管理员会话调用 `GET /api/v1/settings/callback`，读取 `platform_token`、`wecom_callback_path`、`feishu_callback_path`。
- `platform_token` 由主密钥派生，回调 URL 必须带上该查询参数。创建 `wecom_app` 时必须填写 Token 和 EncodingAESKey，否则卡片回调无法验签和解密。

## 第二期拨测

- 控制面默认 Probe 名为 `control-plane`，compose 启动后会自动注册。
- 业务集群要查 Service / ClusterIP 时，再部署一个 `internal` Probe。
- ICMP 需要给 Probe 容器 `NET_RAW` 权限。
- 状态页默认仅登录可见；管理员可打开公开链接 `/status/{slug}`。

健康检查：

```bash
bash scripts/phase1_accept.sh
```

## 第三期 Terraform 与 Operator

- 管理员可在 **设置 → 机器令牌** 创建 Bearer 令牌。Compose 默认令牌是 `compose-admin-api-token`。
- Provider 源码在 `provider/`，示例在 `examples/terraform/`。资源覆盖服务、排班、升级策略、接入、通知渠道、静默、Monitor 和 OIDC；`easyoncall_user` 数据源按用户名查出排班要用的用户 ID。发布仓库是 [jackzhoumg/terraform-provider-easyoncall](https://github.com/jackzhoumg/terraform-provider-easyoncall)，OpenTofu 源地址是 `jackzhoumg/easyoncall`。
- Operator 源码在 `operator/`，CRD 和 RBAC 在 `operator/config/`。
- 给 Service 或 Ingress 加上 `oncall.easy.dev/enabled: "true"` 后，Operator 会自动生成 HTTP Monitor。
- 管理员可在 **设置 → 抑制** 配置源故障盖住目标告警，**设置 → 知识库** 维护处理步骤。打开故障详情会看到匹配的推荐。统计页会展示按上海时区切周的上一周周报。

用 OpenTofu 安装 Provider 并创建服务和排班：

```hcl
terraform {
  required_providers {
    easyoncall = {
      source  = "jackzhoumg/easyoncall"
      version = "0.5.0"
    }
  }
}
```

```bash
cd examples/terraform
tofu init
tofu apply
```

OpenTofu Registry 收录完成前，`tofu init` 还不能从官方源下载这个 Provider。本机可以先装进 filesystem mirror，示例里的 `source` 和 `version` 保持不变：

```bash
bash scripts/install-provider-mirror.sh
TF_CLI_CONFIG_FILE="$HOME/.terraform.d/easy-oncall/cli.tfrc" tofu init
```

Registry 可用之后，直接 `tofu init` 即可，不必再走 mirror。本地改 Provider 时，可以继续 `cd provider && go build`，再用 `dev_overrides` 指向这个目录。

镜像由 GitHub Actions 构建，推到 GitHub Container Registry：

- `ghcr.io/jackzhoumg/easy-oncall-api`
- `ghcr.io/jackzhoumg/easy-oncall-worker`
- `ghcr.io/jackzhoumg/easy-oncall-probe`
- `ghcr.io/jackzhoumg/easy-oncall-web`
- `ghcr.io/jackzhoumg/easy-oncall-operator`

`main` 会发布 `0.7.1` 和 `latest`，同时带上 commit SHA。版本标签 `v*` 会发布对应版本号。镜像支持 `linux/amd64` 和 `linux/arm64`。

在目标集群安装控制面和 Operator：

```bash
bash deploy/k8s/apply.sh
kubectl apply -f examples/k8s/cluster-demo.yaml
```

默认会在 `easy-oncall` 命名空间启动一份演示用 PostgreSQL。如果集群已经有共享 PostgreSQL，先创建独立数据库和用户，再传入连接串：

```bash
EASYONCALL_DATABASE_URL='postgres://easyoncall:PASSWORD@db.example:5432/easyoncall?sslmode=require' \
  bash deploy/k8s/apply.sh
```

控制面只部署在 `easy-oncall` 命名空间。Web 和 API 用端口转发访问：

```bash
kubectl -n easy-oncall port-forward svc/web 8081:80
kubectl -n easy-oncall port-forward svc/api 8080:8080
```

## 测试

先启动 PostgreSQL：

```bash
make db-up
```

然后运行：

```bash
make test
```

Pull Request 和 `main` 推送会自动跑 GitHub Actions。贡献方式见 [CONTRIBUTING.md](CONTRIBUTING.md)。

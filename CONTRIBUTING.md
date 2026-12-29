# 贡献指南

感谢关注 Easy Oncall。提交改动前请先跑通本地检查，保证主分支随时可发布。

## 开发环境

- Go 1.27.5
- Node 26.15.1
- Docker

## 本地检查

启动 PostgreSQL 后运行后端、Provider 和 Operator 测试：

```bash
make db-up
make test
```

前端：

```bash
cd web
npm ci
npm test -- --run
npm run build
```

提交前确认 Go 代码已经 `gofmt`。

## 持续集成

每个 Pull Request 和 `main` 推送都会跑 GitHub Actions：

- 后端测试，依赖 PostgreSQL 19
- 前端测试和生产构建
- `main` 和版本标签会构建多架构镜像并推到 GHCR

## 提交说明

- 一次提交只做一件事。
- 说明写清楚为什么改，而不只是改了哪些文件。
- 不要提交密钥、`.env`、Terraform state 或本地 kubeconfig。
- 提交作者使用个人公开身份，不要写入公司邮箱、真实集群名或内部地址。

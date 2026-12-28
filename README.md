# Easy Oncall

值班与告警响应服务。第一期提供仓库骨架、配置加载与本地 PostgreSQL 依赖。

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

## 测试

先启动 PostgreSQL：

```bash
make db-up
```

然后运行：

```bash
make test
```

package main

import (
	"context"
	"log"
	"net/http"

	"github.com/jackzhoumg/easy-oncall/internal/config"
	"github.com/jackzhoumg/easy-oncall/internal/httpapi"
	"github.com/jackzhoumg/easy-oncall/internal/store"
)

// main 是 API 进程入口。运维系统通常拆成两个进程：
// API 负责接收 HTTP（登录、配置、告警接入、卡片回调），
// worker 负责后台任务（升级通知、静默到期、延时到期）。
// 这里按“加载配置 → 迁移数据库 → 打开连接池 → 引导默认数据 → 监听端口”启动。
func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	// 启动时自动把 schema 升到最新，避免手工跑 SQL。golang-migrate 会记录已执行版本。
	if err := store.Migrate(cfg.DatabaseURL); err != nil {
		log.Fatal(err)
	}
	db, err := store.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	srv := httpapi.New(cfg, db)
	// 首次启动没有 admin 用户时，用环境变量密码创建，否则系统无法登录。
	if err := srv.BootstrapAdmin(context.Background()); err != nil {
		log.Fatal(err)
	}
	// 保证内置“只通知管理员”策略和 unrouted 兜底服务存在，告警找不到归属时仍能升级。
	if err := srv.BootstrapDefaults(context.Background()); err != nil {
		log.Fatal(err)
	}
	if err := srv.BootstrapProbeDefaults(context.Background()); err != nil {
		log.Fatal(err)
	}
	// Terraform / Operator 用机器令牌调管理 API。环境变量有值时登记成 admin 的 bootstrap 令牌。
	if err := srv.BootstrapAPIToken(context.Background()); err != nil {
		log.Fatal(err)
	}

	log.Printf("listening on %s", cfg.HTTPAddr)
	if err := http.ListenAndServe(cfg.HTTPAddr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
}

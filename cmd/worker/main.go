package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/config"
	"github.com/jackzhoumg/easy-oncall/internal/escalate"
	"github.com/jackzhoumg/easy-oncall/internal/jobs"
	"github.com/jackzhoumg/easy-oncall/internal/monitor"
	"github.com/jackzhoumg/easy-oncall/internal/notify/deliver"
	"github.com/jackzhoumg/easy-oncall/internal/ops"
	"github.com/jackzhoumg/easy-oncall/internal/report"
	"github.com/jackzhoumg/easy-oncall/internal/store"
)

// main 是后台 worker 进程入口。它不对外提供 HTTP，而是循环消费 PostgreSQL 任务队列。
// worker/queue 模式：API 把“处理告警、发通知、升级”写成 jobs 表里的任务，worker 负责领取并执行。
func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if err := store.Migrate(cfg.DatabaseURL); err != nil {
		log.Fatal(err)
	}
	db, err := store.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	queue := jobs.New(db)
	// 上次进程被杀掉时，已领取但未完成的任务会停在 locked_at 非空。
	// 启动时全部解锁，避免任务永远卡死。这是队列系统常见的 crash recovery。
	if err := queue.UnlockLocked(context.Background()); err != nil {
		log.Fatal(err)
	}
	engine := escalate.NewEngine(db)
	engine.SetNotifier(deliver.NewSender(db, []byte(cfg.MasterKey)))
	runtime := monitor.NewRuntime(db)
	watcher := ops.NewWatcher(db)
	watcher.SetNotifier(deliver.NewSender(db, []byte(cfg.MasterKey)))

	// 收到 SIGINT/SIGTERM 后取消 ctx，循环退出。这是优雅停机（graceful shutdown）的最小实现。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("worker started")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		// 每秒最多领取 20 条到期任务：处理告警、发通知、升级、静默到期等。
		if _, err := engine.DrainOnce(ctx, 20); err != nil && ctx.Err() == nil {
			log.Printf("drain: %v", err)
		}
		// 扫描仍处于 Triggered 的故障，补启动升级；同时给已认领但缺少超时任务的故障补任务。
		if err := engine.MaybeStartOpen(ctx); err != nil && ctx.Err() == nil {
			log.Printf("start: %v", err)
		}
		if err := runtime.Tick(ctx); err != nil && ctx.Err() == nil {
			log.Printf("probe tick: %v", err)
		}
		if err := watcher.TickNoEvents(ctx); err != nil && ctx.Err() == nil {
			log.Printf("integration watch: %v", err)
		}
		if err := watcher.TickHandoffs(ctx); err != nil && ctx.Err() == nil {
			log.Printf("handoff watch: %v", err)
		}
		// 周报按 Asia/Shanghai 的上一周生成。周一上午 9 点前先不切周，避免周日晚上的故障被算进新一周。
		if err := report.MaybeGenerate(ctx, db, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Printf("weekly report: %v", err)
		}
		select {
		case <-ctx.Done():
			log.Printf("worker stopped")
			return
		case <-ticker.C:
		}
	}
}

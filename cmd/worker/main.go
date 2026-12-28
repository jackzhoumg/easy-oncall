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
	"github.com/jackzhoumg/easy-oncall/internal/notify/deliver"
	"github.com/jackzhoumg/easy-oncall/internal/store"
)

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
	if err := queue.UnlockLocked(context.Background()); err != nil {
		log.Fatal(err)
	}
	engine := escalate.NewEngine(db)
	engine.SetNotifier(deliver.NewSender(db, []byte(cfg.MasterKey)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("worker started")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if _, err := engine.DrainOnce(ctx, 20); err != nil && ctx.Err() == nil {
			log.Printf("drain: %v", err)
		}
		if err := engine.MaybeStartOpen(ctx); err != nil && ctx.Err() == nil {
			log.Printf("start: %v", err)
		}
		select {
		case <-ctx.Done():
			log.Printf("worker stopped")
			return
		case <-ticker.C:
		}
	}
}

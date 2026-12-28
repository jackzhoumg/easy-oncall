package main

import (
	"context"
	"log"
	"net/http"

	"github.com/jackzhoumg/easy-oncall/internal/config"
	"github.com/jackzhoumg/easy-oncall/internal/httpapi"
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

	srv := httpapi.New(cfg, db)
	if err := srv.BootstrapAdmin(context.Background()); err != nil {
		log.Fatal(err)
	}
	if err := srv.BootstrapDefaults(context.Background()); err != nil {
		log.Fatal(err)
	}

	log.Printf("listening on %s", cfg.HTTPAddr)
	if err := http.ListenAndServe(cfg.HTTPAddr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
}

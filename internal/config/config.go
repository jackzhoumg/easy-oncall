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

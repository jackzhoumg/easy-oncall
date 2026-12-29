package config

import (
	"fmt"
	"os"
)

// Config 保存进程启动所需的环境变量。运维服务通常用 12-factor 风格：配置不写死在代码里，而从环境读取。
type Config struct {
	HTTPAddr          string
	DatabaseURL       string
	MasterKey         string
	SessionCookieName string
}

// Load 读取环境变量并做最小校验。
// MasterKey 必须正好 32 字节，因为它直接作为 AES-256 密钥，用来加密通知渠道密钥。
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

// getenv 在环境变量为空时回退到默认值。这是配置加载里常见的 fallback 写法。
func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

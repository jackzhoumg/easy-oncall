package store

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

// Migrate 把数据库 schema 升级到 migrations 目录中的最新版本。
// 数据库迁移（migration）让表结构变更可版本化、可重复执行。
// ErrNoChange 表示已经是最新，不算失败。
func Migrate(databaseURL string) error {
	source, err := migrationsSourceURL()
	if err != nil {
		return err
	}
	m, err := migrate.New(source, databaseURL)
	if err != nil {
		return err
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

// migrationsSourceURL 从当前工作目录向上查找 migrations 目录。
// 这样无论从仓库根目录还是 cmd/api 启动，都能找到同一套 SQL 文件。
func migrationsSourceURL() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "migrations")
		info, statErr := os.Stat(candidate)
		if statErr == nil && info.IsDir() {
			return "file://" + candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "file://migrations", nil
}

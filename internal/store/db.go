package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB 封装 PostgreSQL 连接池。连接池避免每次请求都新建 TCP 连接，是后端访问数据库的标准做法。
type DB struct {
	pool *pgxpool.Pool
}

// Open 创建连接池并立刻 Ping，确保进程启动时就能发现数据库不可达，而不是等到第一次业务请求才失败。
func Open(ctx context.Context, databaseURL string) (*DB, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

// Close 关闭连接池。进程退出前应调用，把连接还给数据库。
func (db *DB) Close() {
	db.pool.Close()
}

// QueryRow 执行最多返回一行的查询，例如按 ID 取用户。
func (db *DB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return db.pool.QueryRow(ctx, sql, args...)
}

// Query 执行可能返回多行的查询。调用方必须 Close 返回的 Rows。
func (db *DB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return db.pool.Query(ctx, sql, args...)
}

// Exec 执行 INSERT/UPDATE/DELETE 等不需要结果集的语句。
func (db *DB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return db.pool.Exec(ctx, sql, args...)
}

// Begin 开启事务。告警入库、故障状态变更等需要“多步要么全成功要么全失败”时使用。
func (db *DB) Begin(ctx context.Context) (pgx.Tx, error) {
	return db.pool.Begin(ctx)
}

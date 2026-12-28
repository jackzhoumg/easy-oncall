package store

import (
	"context"
	"os"
	"testing"
)

func TestMigrateCreatesUsersTable(t *testing.T) {
	dsn := os.Getenv("EASYONCALL_DATABASE_URL")
	if dsn == "" {
		t.Skip("EASYONCALL_DATABASE_URL not set")
	}
	if err := Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(context.Background(), `select count(*) from users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
}

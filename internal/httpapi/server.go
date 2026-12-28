package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/config"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const sessionTTLHours = 12

type Server struct {
	cfg     config.Config
	db      *store.DB
	queries *sqlc.Queries
}

func New(cfg config.Config, db *store.DB) *Server {
	return &Server{
		cfg:     cfg,
		db:      db,
		queries: sqlc.New(db),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/login", s.handleLogin)
	return s.withSession(mux)
}

func (s *Server) BootstrapAdmin(ctx context.Context) error {
	_, err := s.queries.GetUserByUsername(ctx, "admin")
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	password := os.Getenv("EASYONCALL_BOOTSTRAP_ADMIN_PASSWORD")
	if password == "" {
		return fmt.Errorf("EASYONCALL_BOOTSTRAP_ADMIN_PASSWORD is required to create admin")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Username:     "admin",
		PasswordHash: hash,
		DisplayName:  "Admin",
		Role:         "admin",
		WecomUserid:  pgtype.Text{},
		FeishuOpenID: pgtype.Text{},
		Phone:        pgtype.Text{},
	})
	return err
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

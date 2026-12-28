package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/config"
	"github.com/jackzhoumg/easy-oncall/internal/escalate"
	"github.com/jackzhoumg/easy-oncall/internal/notify/deliver"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	sessionTTLHours     = 12
	adminOnlyPolicyName = "admin-only"
	unroutedServiceName = "unrouted"
	maxPageSize         = 100
	maxRequestBodyBytes = 1 << 20
)

type Server struct {
	cfg      config.Config
	db       *store.DB
	queries  *sqlc.Queries
	escalate *escalate.Engine
	sender   *deliver.Sender
}

func New(cfg config.Config, db *store.DB) *Server {
	engine := escalate.NewEngine(db)
	sender := deliver.NewSender(db, []byte(cfg.MasterKey))
	engine.SetNotifier(sender)
	return &Server{
		cfg:      cfg,
		db:       db,
		queries:  sqlc.New(db),
		escalate: engine,
		sender:   sender,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("POST /api/v1/login", s.handleLogin)
	mux.Handle("GET /api/v1/me", s.requireAuth(http.HandlerFunc(s.handleMe)))

	mux.Handle("GET /api/v1/users", s.requireAuth(http.HandlerFunc(s.handleListUsers)))
	mux.Handle("POST /api/v1/users", s.requireAdmin(http.HandlerFunc(s.handleCreateUser)))
	mux.Handle("GET /api/v1/users/{id}", s.requireAuth(http.HandlerFunc(s.handleGetUser)))
	mux.Handle("PUT /api/v1/users/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateUser)))
	mux.Handle("DELETE /api/v1/users/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteUser)))

	mux.Handle("GET /api/v1/teams", s.requireAuth(http.HandlerFunc(s.handleListTeams)))
	mux.Handle("POST /api/v1/teams", s.requireAdmin(http.HandlerFunc(s.handleCreateTeam)))
	mux.Handle("GET /api/v1/teams/{id}", s.requireAuth(http.HandlerFunc(s.handleGetTeam)))
	mux.Handle("PUT /api/v1/teams/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateTeam)))
	mux.Handle("DELETE /api/v1/teams/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteTeam)))

	mux.Handle("GET /api/v1/services", s.requireAuth(http.HandlerFunc(s.handleListServices)))
	mux.Handle("POST /api/v1/services", s.requireAdmin(http.HandlerFunc(s.handleCreateService)))
	mux.Handle("GET /api/v1/services/{id}", s.requireAuth(http.HandlerFunc(s.handleGetService)))
	mux.Handle("PUT /api/v1/services/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateService)))
	mux.Handle("DELETE /api/v1/services/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteService)))

	mux.Handle("GET /api/v1/escalation-policies", s.requireAuth(http.HandlerFunc(s.handleListEscalationPolicies)))
	mux.Handle("POST /api/v1/escalation-policies", s.requireAdmin(http.HandlerFunc(s.handleCreateEscalationPolicy)))
	mux.Handle("GET /api/v1/escalation-policies/{id}", s.requireAuth(http.HandlerFunc(s.handleGetEscalationPolicy)))
	mux.Handle("PUT /api/v1/escalation-policies/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateEscalationPolicy)))
	mux.Handle("DELETE /api/v1/escalation-policies/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteEscalationPolicy)))

	mux.Handle("GET /api/v1/schedules", s.requireAuth(http.HandlerFunc(s.handleListSchedules)))
	mux.Handle("POST /api/v1/schedules", s.requireAdmin(http.HandlerFunc(s.handleCreateSchedule)))
	mux.Handle("GET /api/v1/schedules/{id}", s.requireAuth(http.HandlerFunc(s.handleGetSchedule)))
	mux.Handle("PUT /api/v1/schedules/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateSchedule)))
	mux.Handle("DELETE /api/v1/schedules/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteSchedule)))
	mux.Handle("GET /api/v1/schedules/{id}/oncall", s.requireAuth(http.HandlerFunc(s.handleGetOnCall)))
	mux.Handle("GET /api/v1/schedules/{id}/overrides", s.requireAuth(http.HandlerFunc(s.handleListOverrides)))
	mux.Handle("POST /api/v1/schedules/{id}/overrides", s.requireAdmin(http.HandlerFunc(s.handleCreateOverride)))
	mux.Handle("GET /api/v1/schedules/{id}/overrides/{override_id}", s.requireAuth(http.HandlerFunc(s.handleGetOverride)))
	mux.Handle("PUT /api/v1/schedules/{id}/overrides/{override_id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateOverride)))
	mux.Handle("DELETE /api/v1/schedules/{id}/overrides/{override_id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteOverride)))

	mux.Handle("GET /api/v1/channels", s.requireAuth(http.HandlerFunc(s.handleListChannels)))
	mux.Handle("POST /api/v1/channels", s.requireAdmin(http.HandlerFunc(s.handleCreateChannel)))
	mux.Handle("GET /api/v1/channels/{id}", s.requireAuth(http.HandlerFunc(s.handleGetChannel)))
	mux.Handle("PUT /api/v1/channels/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateChannel)))
	mux.Handle("DELETE /api/v1/channels/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteChannel)))
	mux.Handle("POST /api/v1/channels/{id}/test", s.requireAdmin(http.HandlerFunc(s.handleTestChannel)))
	mux.Handle("GET /api/v1/settings/callback", s.requireAdmin(http.HandlerFunc(s.handleCallbackSettings)))

	mux.HandleFunc("POST /api/v1/callbacks/wecom", s.handleWeComCallback)
	mux.HandleFunc("GET /api/v1/callbacks/wecom", s.handleWeComCallback)
	mux.HandleFunc("POST /api/v1/callbacks/feishu", s.handleFeishuCallback)

	mux.Handle("GET /api/v1/integrations", s.requireAuth(http.HandlerFunc(s.handleListIntegrations)))
	mux.Handle("POST /api/v1/integrations", s.requireAdmin(http.HandlerFunc(s.handleCreateIntegration)))
	mux.Handle("GET /api/v1/integrations/{id}", s.requireAuth(http.HandlerFunc(s.handleGetIntegration)))
	mux.Handle("PUT /api/v1/integrations/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateIntegration)))
	mux.Handle("DELETE /api/v1/integrations/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteIntegration)))

	mux.HandleFunc("POST /api/v1/integrations/{key}/webhook", s.handleWebhookIngest)
	mux.HandleFunc("POST /api/v1/integrations/{key}/alertmanager", s.handleAlertmanagerIngest)

	mux.Handle("GET /api/v1/silences", s.requireAuth(http.HandlerFunc(s.handleListSilences)))
	mux.Handle("POST /api/v1/silences", s.requireAdmin(http.HandlerFunc(s.handleCreateSilence)))
	mux.Handle("GET /api/v1/silences/{id}", s.requireAuth(http.HandlerFunc(s.handleGetSilence)))
	mux.Handle("PUT /api/v1/silences/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateSilence)))
	mux.Handle("DELETE /api/v1/silences/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteSilence)))

	mux.Handle("GET /api/v1/incidents", s.requireAuth(http.HandlerFunc(s.handleListIncidents)))
	mux.Handle("POST /api/v1/incidents", s.requireAuth(http.HandlerFunc(s.handleCreateIncident)))
	mux.Handle("GET /api/v1/incidents/{id}", s.requireAuth(http.HandlerFunc(s.handleGetIncident)))
	mux.Handle("POST /api/v1/incidents/{id}/ack", s.requireAuth(http.HandlerFunc(s.handleAckIncident)))
	mux.Handle("POST /api/v1/incidents/{id}/unack", s.requireAuth(http.HandlerFunc(s.handleUnackIncident)))
	mux.Handle("POST /api/v1/incidents/{id}/snooze", s.requireAuth(http.HandlerFunc(s.handleSnoozeIncident)))
	mux.Handle("POST /api/v1/incidents/{id}/reassign", s.requireAuth(http.HandlerFunc(s.handleReassignIncident)))
	mux.Handle("POST /api/v1/incidents/{id}/resolve", s.requireAuth(http.HandlerFunc(s.handleResolveIncident)))
	mux.Handle("POST /api/v1/incidents/{id}/comments", s.requireAuth(http.HandlerFunc(s.handleCommentIncident)))

	mux.Handle("GET /api/v1/stats/overview", s.requireAuth(http.HandlerFunc(s.handleStatsOverview)))

	return s.withSession(mux)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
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

func (s *Server) currentNotifyAdmin(ctx context.Context) (sqlc.User, error) {
	return s.pickNotifyAdmin(ctx, s.queries, pgtype.UUID{}, false)
}

func (s *Server) currentNotifyAdminExcluding(ctx context.Context, exclude pgtype.UUID) (sqlc.User, error) {
	return s.pickNotifyAdmin(ctx, s.queries, exclude, true)
}

func (s *Server) pickNotifyAdmin(ctx context.Context, q *sqlc.Queries, exclude pgtype.UUID, excluding bool) (sqlc.User, error) {
	admin, err := q.GetUserByUsername(ctx, "admin")
	if err == nil && admin.Role == "admin" && (!excluding || admin.ID != exclude) {
		return admin, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.User{}, err
	}
	if excluding {
		admin, err = q.GetFirstAdminExcluding(ctx, exclude)
	} else {
		admin, err = q.GetFirstAdmin(ctx)
	}
	if err != nil {
		return sqlc.User{}, fmt.Errorf("notify-admin-only requires an admin user: %w", err)
	}
	return admin, nil
}

func (s *Server) restoreAdminOnlyPolicyName(ctx context.Context, q *sqlc.Queries, policy sqlc.EscalationPolicy) (sqlc.EscalationPolicy, error) {
	if policy.Name == adminOnlyPolicyName {
		return policy, nil
	}
	updated, err := q.UpdateEscalationPolicy(ctx, sqlc.UpdateEscalationPolicyParams{
		ID:                 policy.ID,
		Name:               adminOnlyPolicyName,
		AckTimeoutSeconds:  policy.AckTimeoutSeconds,
		AckEscalateSeconds: policy.AckEscalateSeconds,
		LoopLastLevel:      policy.LoopLastLevel,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return policy, nil
		}
		return sqlc.EscalationPolicy{}, err
	}
	return updated, nil
}

func (s *Server) markBuiltinPolicy(ctx context.Context, q *sqlc.Queries, policy sqlc.EscalationPolicy) (sqlc.EscalationPolicy, error) {
	if policy.Builtin {
		return s.restoreAdminOnlyPolicyName(ctx, q, policy)
	}
	marked, err := q.MarkEscalationPolicyBuiltin(ctx, policy.ID)
	if err != nil {
		return sqlc.EscalationPolicy{}, err
	}
	return s.restoreAdminOnlyPolicyName(ctx, q, marked)
}

func (s *Server) loadBuiltinAdminOnlyPolicy(ctx context.Context, q *sqlc.Queries) (sqlc.EscalationPolicy, error) {
	policy, err := q.GetBuiltinEscalationPolicy(ctx)
	if err == nil {
		return s.restoreAdminOnlyPolicyName(ctx, q, policy)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.EscalationPolicy{}, err
	}

	named, namedErr := q.GetEscalationPolicyByName(ctx, adminOnlyPolicyName)
	if namedErr == nil {
		return s.markBuiltinPolicy(ctx, q, named)
	}
	if !errors.Is(namedErr, pgx.ErrNoRows) {
		return sqlc.EscalationPolicy{}, namedErr
	}

	unrouted, unroutedErr := q.GetServiceByName(ctx, unroutedServiceName)
	if unroutedErr == nil {
		bound, err := q.GetEscalationPolicy(ctx, unrouted.EscalationPolicyID)
		if err != nil {
			return sqlc.EscalationPolicy{}, err
		}
		return s.markBuiltinPolicy(ctx, q, bound)
	}
	if !errors.Is(unroutedErr, pgx.ErrNoRows) {
		return sqlc.EscalationPolicy{}, unroutedErr
	}

	created, err := q.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name:               adminOnlyPolicyName,
		AckTimeoutSeconds:  1800,
		AckEscalateSeconds: 900,
		LoopLastLevel:      true,
	})
	if err != nil {
		return sqlc.EscalationPolicy{}, err
	}
	return s.markBuiltinPolicy(ctx, q, created)
}

func (s *Server) ensureAdminOnlyPolicy(ctx context.Context, q *sqlc.Queries, policyID pgtype.UUID, admin sqlc.User) error {
	steps, err := q.ListEscalationSteps(ctx, policyID)
	if err != nil {
		return err
	}
	if len(steps) == 1 && steps[0].StepOrder == 1 && steps[0].TargetType == "user" && steps[0].TargetID == admin.ID {
		return nil
	}
	if err := q.DeleteEscalationSteps(ctx, policyID); err != nil {
		return err
	}
	_, err = q.CreateEscalationStep(ctx, sqlc.CreateEscalationStepParams{
		PolicyID:    policyID,
		StepOrder:   1,
		WaitSeconds: 300,
		TargetType:  "user",
		TargetID:    admin.ID,
	})
	return err
}

func (s *Server) repairBuiltinPolicyReferences(ctx context.Context) error {
	return s.repairBuiltinPolicyReferencesExcluding(ctx, pgtype.UUID{})
}

func (s *Server) repairBuiltinPolicyReferencesExcluding(ctx context.Context, exclude pgtype.UUID) error {
	return s.repairBuiltinPolicyReferencesWith(ctx, s.queries, exclude)
}

func (s *Server) repairBuiltinPolicyReferencesWith(ctx context.Context, q *sqlc.Queries, exclude pgtype.UUID) error {
	var admin sqlc.User
	var err error
	if exclude.Valid {
		admin, err = s.pickNotifyAdmin(ctx, q, exclude, true)
	} else {
		admin, err = s.pickNotifyAdmin(ctx, q, pgtype.UUID{}, false)
	}
	if err != nil {
		return err
	}
	policy, err := s.loadBuiltinAdminOnlyPolicy(ctx, q)
	if err != nil {
		return err
	}
	return s.ensureAdminOnlyPolicy(ctx, q, policy.ID, admin)
}

func (s *Server) BootstrapDefaults(ctx context.Context) error {
	admin, err := s.currentNotifyAdmin(ctx)
	if err != nil {
		return err
	}

	policy, err := s.loadBuiltinAdminOnlyPolicy(ctx, s.queries)
	if err != nil {
		return err
	}
	if err := s.ensureAdminOnlyPolicy(ctx, s.queries, policy.ID, admin); err != nil {
		return err
	}

	unrouted, err := s.queries.GetServiceByName(ctx, unroutedServiceName)
	if err == nil {
		if unrouted.EscalationPolicyID != policy.ID {
			_, err = s.queries.UpdateService(ctx, sqlc.UpdateServiceParams{
				ID:                     unrouted.ID,
				Name:                   unrouted.Name,
				EscalationPolicyID:     policy.ID,
				AggregateWindowSeconds: unrouted.AggregateWindowSeconds,
				IgnoreLabels:           unrouted.IgnoreLabels,
			})
			return err
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = s.queries.CreateService(ctx, sqlc.CreateServiceParams{
		Name:                   unroutedServiceName,
		EscalationPolicyID:     policy.ID,
		AggregateWindowSeconds: 300,
		IgnoreLabels:           []string{},
	})
	return err
}

type pageParams struct {
	Page     int
	PageSize int
	Limit    int32
	Offset   int32
}

type listResponse struct {
	Items    any   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

func parsePage(r *http.Request) pageParams {
	page := 1
	pageSize := 20
	if v := r.URL.Query().Get("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}
	if v := r.URL.Query().Get("page_size"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			pageSize = n
		}
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	return pageParams{
		Page:     page,
		PageSize: pageSize,
		Limit:    int32(pageSize),
		Offset:   int32((page - 1) * pageSize),
	}
}

func writeList(w http.ResponseWriter, items any, page pageParams, total int64) {
	writeJSON(w, http.StatusOK, listResponse{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    total,
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

var errBodyTooLarge = errors.New("request body too large")

func decodeJSON(r *http.Request, dst any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxRequestBodyBytes {
		return errBodyTooLarge
	}
	return json.Unmarshal(raw, dst)
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

func optionalText(v string) pgtype.Text {
	if v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: v, Valid: true}
}

func textOrEmpty(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func pathID(r *http.Request) (pgtype.UUID, error) {
	return parseUUID(r.PathValue("id"))
}

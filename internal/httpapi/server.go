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
	"github.com/jackzhoumg/easy-oncall/internal/monitor"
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

// Server 是 HTTP API 的聚合根：持有配置、数据库、升级引擎和通知发送器。
type Server struct {
	cfg      config.Config
	db       *store.DB
	queries  *sqlc.Queries
	escalate *escalate.Engine
	sender   *deliver.Sender
	runtime  *monitor.Runtime
}

// New 组装 HTTP Server：创建升级引擎和通知发送器，并把 Sender 注入引擎作为 Notifier。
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
		runtime:  monitor.NewRuntime(db),
	}
}

func (s *Server) withTx(ctx context.Context, fn func(*sqlc.Queries) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(s.queries.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Handler 注册全部路由。
// 需要登录的接口包一层 requireAuth / requireAdmin（middleware）。
// 告警接入和 IM 回调不走用户会话，分别用集成密钥和平台回调令牌鉴权。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("POST /api/v1/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/methods", s.handleAuthMethods)
	mux.HandleFunc("GET /api/v1/oidc/start", s.handleOIDCStart)
	mux.HandleFunc("GET /api/v1/oidc/callback", s.handleOIDCCallback)
	mux.Handle("GET /api/v1/me", s.requireAuth(http.HandlerFunc(s.handleMe)))
	mux.Handle("GET /api/v1/settings/oidc", s.requireAdmin(http.HandlerFunc(s.handleGetOIDCSettings)))
	mux.Handle("PUT /api/v1/settings/oidc", s.requireAdmin(http.HandlerFunc(s.handlePutOIDCSettings)))
	mux.Handle("GET /api/v1/tokens", s.requireAdmin(http.HandlerFunc(s.handleListTokens)))
	mux.Handle("POST /api/v1/tokens", s.requireAdmin(http.HandlerFunc(s.handleCreateToken)))
	mux.Handle("DELETE /api/v1/tokens/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteToken)))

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
	mux.Handle("GET /api/v1/services/{id}/escalation-rules", s.requireAuth(http.HandlerFunc(s.handleListServiceEscalationRules)))
	mux.Handle("PUT /api/v1/services/{id}/escalation-rules", s.requireAdmin(http.HandlerFunc(s.handlePutServiceEscalationRules)))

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
	mux.Handle("GET /api/v1/schedules/{id}/layers", s.requireAuth(http.HandlerFunc(s.handleListScheduleLayers)))
	mux.Handle("PUT /api/v1/schedules/{id}/layers", s.requireAdmin(http.HandlerFunc(s.handlePutScheduleLayers)))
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
	mux.Handle("POST /api/v1/integrations/{id}/test", s.requireAdmin(http.HandlerFunc(s.handleTestIntegration)))

	mux.HandleFunc("POST /api/v1/integrations/{key}/webhook", s.handleWebhookIngest)
	mux.HandleFunc("POST /api/v1/integrations/{key}/alertmanager", s.handleAlertmanagerIngest)
	// Alertmanager 原生 webhook 更适合把密钥放在 Authorization 里，URL 保持固定，避免密钥进访问日志。
	mux.HandleFunc("POST /api/v1/webhook", s.handleWebhookIngest)
	mux.HandleFunc("POST /api/v1/alertmanager", s.handleAlertmanagerIngest)

	mux.Handle("GET /api/v1/silences", s.requireAuth(http.HandlerFunc(s.handleListSilences)))
	mux.Handle("POST /api/v1/silences", s.requireAdmin(http.HandlerFunc(s.handleCreateSilence)))
	mux.Handle("GET /api/v1/silences/{id}", s.requireAuth(http.HandlerFunc(s.handleGetSilence)))
	mux.Handle("PUT /api/v1/silences/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateSilence)))
	mux.Handle("DELETE /api/v1/silences/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteSilence)))

	mux.Handle("GET /api/v1/inhibition-rules", s.requireAuth(http.HandlerFunc(s.handleListInhibitionRules)))
	mux.Handle("POST /api/v1/inhibition-rules", s.requireAdmin(http.HandlerFunc(s.handleCreateInhibitionRule)))
	mux.Handle("GET /api/v1/inhibition-rules/{id}", s.requireAuth(http.HandlerFunc(s.handleGetInhibitionRule)))
	mux.Handle("PUT /api/v1/inhibition-rules/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateInhibitionRule)))
	mux.Handle("DELETE /api/v1/inhibition-rules/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteInhibitionRule)))

	mux.Handle("GET /api/v1/kb-articles", s.requireAuth(http.HandlerFunc(s.handleListKBArticles)))
	mux.Handle("POST /api/v1/kb-articles", s.requireAdmin(http.HandlerFunc(s.handleCreateKBArticle)))
	mux.Handle("GET /api/v1/kb-articles/{id}", s.requireAuth(http.HandlerFunc(s.handleGetKBArticle)))
	mux.Handle("PUT /api/v1/kb-articles/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateKBArticle)))
	mux.Handle("DELETE /api/v1/kb-articles/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteKBArticle)))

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
	mux.Handle("GET /api/v1/reports/weekly", s.requireAuth(http.HandlerFunc(s.handleListWeeklyReports)))

	mux.Handle("GET /api/v1/monitors", s.requireAuth(http.HandlerFunc(s.handleListMonitors)))
	mux.Handle("POST /api/v1/monitors", s.requireAdmin(http.HandlerFunc(s.handleCreateMonitor)))
	mux.Handle("POST /api/v1/monitors/preview-test", s.requireAdmin(http.HandlerFunc(s.handlePreviewTestMonitor)))
	mux.Handle("GET /api/v1/monitors/{id}", s.requireAuth(http.HandlerFunc(s.handleGetMonitor)))
	mux.Handle("PUT /api/v1/monitors/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateMonitor)))
	mux.Handle("DELETE /api/v1/monitors/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteMonitor)))
	mux.Handle("POST /api/v1/monitors/{id}/pause", s.requireAdmin(http.HandlerFunc(s.handlePauseMonitor)))
	mux.Handle("POST /api/v1/monitors/{id}/resume", s.requireAdmin(http.HandlerFunc(s.handleResumeMonitor)))
	mux.Handle("POST /api/v1/monitors/{id}/test", s.requireAdmin(http.HandlerFunc(s.handleTestMonitor)))
	mux.Handle("GET /api/v1/monitors/{id}/results", s.requireAuth(http.HandlerFunc(s.handleListMonitorResults)))

	mux.Handle("GET /api/v1/probes", s.requireAuth(http.HandlerFunc(s.handleListProbes)))
	mux.Handle("POST /api/v1/probes", s.requireAdmin(http.HandlerFunc(s.handleCreateProbe)))
	mux.Handle("GET /api/v1/probes/{id}", s.requireAuth(http.HandlerFunc(s.handleGetProbe)))
	mux.Handle("PUT /api/v1/probes/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateProbe)))
	mux.Handle("DELETE /api/v1/probes/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteProbe)))
	mux.Handle("POST /api/v1/probes/{id}/register-token", s.requireAdmin(http.HandlerFunc(s.handleRotateProbeRegisterToken)))

	mux.Handle("GET /api/v1/status-pages", s.requireAuth(http.HandlerFunc(s.handleListStatusPages)))
	mux.Handle("POST /api/v1/status-pages", s.requireAdmin(http.HandlerFunc(s.handleCreateStatusPage)))
	mux.Handle("GET /api/v1/status-pages/{id}", s.requireAuth(http.HandlerFunc(s.handleGetStatusPage)))
	mux.Handle("PUT /api/v1/status-pages/{id}", s.requireAdmin(http.HandlerFunc(s.handleUpdateStatusPage)))
	mux.Handle("DELETE /api/v1/status-pages/{id}", s.requireAdmin(http.HandlerFunc(s.handleDeleteStatusPage)))

	mux.HandleFunc("POST /api/v1/probes/register", s.handleProbeRegister)
	mux.HandleFunc("GET /api/v1/probes/jobs", s.handleProbeJobs)
	mux.HandleFunc("POST /api/v1/probes/results", s.handleProbeResults)
	mux.HandleFunc("POST /api/v1/probes/heartbeat", s.handleProbeHeartbeat)
	mux.HandleFunc("POST /api/v1/heartbeats/{token}", s.handleHeartbeat)
	mux.HandleFunc("GET /api/v1/public/status-pages/{slug}", s.handlePublicStatusPage)

	return s.withSession(mux)
}

// handleHealthz 给负载均衡或 Kubernetes 探活。返回 200 表示进程还在听端口。
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// BootstrapAdmin 在库中还没有 admin 用户时创建初始管理员。已存在则直接返回，保证可重复启动。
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

// currentNotifyAdmin 选出内置策略要通知的管理员，优先用户名为 admin 的账号。
func (s *Server) currentNotifyAdmin(ctx context.Context) (sqlc.User, error) {
	return s.pickNotifyAdmin(ctx, s.queries, pgtype.UUID{}, false)
}

// currentNotifyAdminExcluding 在删除或降级某个 admin 时，选出另一个仍可用的管理员。
func (s *Server) currentNotifyAdminExcluding(ctx context.Context, exclude pgtype.UUID) (sqlc.User, error) {
	return s.pickNotifyAdmin(ctx, s.queries, exclude, true)
}

// pickNotifyAdmin 优先取用户名 admin；没有则取库里第一个 admin。excluding 为 true 时跳过 exclude。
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

// restoreAdminOnlyPolicyName 把内置策略名称恢复成 admin-only，防止被误改后找不到兜底策略。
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
		NotifyDelaySeconds: policy.NotifyDelaySeconds,
		MessageTemplate:    policy.MessageTemplate,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return policy, nil
		}
		return sqlc.EscalationPolicy{}, err
	}
	return updated, nil
}

// markBuiltinPolicy 把策略标记为 builtin，并恢复 admin-only 名称。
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

// loadBuiltinAdminOnlyPolicy 加载或创建内置 admin-only 策略。
// 查找顺序：已标记 builtin → 名为 admin-only → unrouted 服务当前绑定的策略 → 新建。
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

// ensureAdminOnlyPolicy 保证内置策略只有一步：通知指定 admin。步骤不对就删掉重写。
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

// repairBuiltinPolicyReferences 在管理员变动后，把内置策略重新指向一个现存 admin。
func (s *Server) repairBuiltinPolicyReferences(ctx context.Context) error {
	return s.repairBuiltinPolicyReferencesExcluding(ctx, pgtype.UUID{})
}

// repairBuiltinPolicyReferencesExcluding 修复内置策略时排除即将删除或降级的用户。
func (s *Server) repairBuiltinPolicyReferencesExcluding(ctx context.Context, exclude pgtype.UUID) error {
	return s.repairBuiltinPolicyReferencesWith(ctx, s.queries, exclude)
}

// repairBuiltinPolicyReferencesWith 在指定 Queries（可处于事务中）上修复内置策略指向。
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

// BootstrapDefaults 确保内置 admin-only 升级策略和 unrouted 服务存在。
// 找不到归属服务的告警会落到 unrouted，并通知管理员，避免告警石沉大海。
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

// pageParams 是解析后的分页参数。Limit/Offset 直接给 SQL 用。
type pageParams struct {
	Page     int
	PageSize int
	Limit    int32
	Offset   int32
}

// listResponse 是列表接口的统一 JSON 外壳。
type listResponse struct {
	Items    any   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

// parsePage 解析 page / page_size。非法值回退默认；page_size 上限 100，防止一次拉太多行。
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

// writeList 写出带分页信息的列表响应。
func writeList(w http.ResponseWriter, items any, page pageParams, total int64) {
	writeJSON(w, http.StatusOK, listResponse{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    total,
	})
}

// writeJSON 写出 JSON 响应并设置 Content-Type。
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeError 写出 {"error": code} 形式的错误响应。
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

// errBodyTooLarge 表示请求体超过 1MiB。
var errBodyTooLarge = errors.New("request body too large")

// decodeJSON 限制请求体最大 1MiB，防止超大 payload 把内存打满。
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

// formatUUID 把 UUID 格式化成带连字符的小写字符串；无效值返回空串。
func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// parseUUID 把字符串解析成 pgtype.UUID。
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

// optionalText 空字符串存成 SQL NULL。
func optionalText(v string) pgtype.Text {
	if v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: v, Valid: true}
}

// textOrEmpty 把可空文本转成字符串，NULL 变成空串。
func textOrEmpty(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

// isUniqueViolation 识别 PostgreSQL 唯一约束冲突（SQLSTATE 23505），HTTP 层通常映射成 409。
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// isForeignKeyViolation 识别 PostgreSQL 外键冲突（SQLSTATE 23503），通常表示仍被其他表引用。
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// pathID 从路径参数 id 解析 UUID。
func pathID(r *http.Request) (pgtype.UUID, error) {
	return parseUUID(r.PathValue("id"))
}

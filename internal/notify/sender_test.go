package notify_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/escalate"
	"github.com/jackzhoumg/easy-oncall/internal/jobs"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/deliver"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const testDBLockKey = 87236401
const testDSNEnv = "EASYONCALL_DATABASE_URL"
const testMasterKey = "0123456789abcdef0123456789abcdef"

func lockSharedTestDB(t *testing.T, dsn string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, testDBLockKey); err != nil {
		_ = conn.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `select pg_advisory_unlock($1)`, testDBLockKey)
		_ = conn.Close(context.Background())
	})
}

type sendHarness struct {
	t         *testing.T
	db        *store.DB
	queries   *sqlc.Queries
	engine    *escalate.Engine
	sender    *deliver.Sender
	userID    pgtype.UUID
	policyID  pgtype.UUID
	serviceID pgtype.UUID
	appHits   atomic.Int32
	botHits   atomic.Int32
	appFail   atomic.Bool
	appSrv    *httptest.Server
	botSrv    *httptest.Server
}

func newSendHarness(t *testing.T) *sendHarness {
	t.Helper()
	dsn := os.Getenv(testDSNEnv)
	if dsn == "" {
		t.Fatal("EASYONCALL_DATABASE_URL not set")
	}
	lockSharedTestDB(t, dsn)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `
		truncate table
			api_tokens,
			status_page_monitors, status_pages, probe_test_requests, heartbeats,
			monitor_states, monitor_probe_states, monitor_results, monitor_probes,
			probe_credentials, monitors, probes,
			weekly_reports, kb_articles, inhibition_rules,
			notification_deliveries, jobs, silences, incident_events, incident_alerts,
			incidents, alerts, schedule_overrides, schedules, notification_channels,
			integrations, services, escalation_steps, escalation_policies,
			team_members, teams, sessions, users,
			oidc_login_states, user_oidc_identities
		restart identity cascade`); err != nil {
		t.Fatal(err)
	}

	h := &sendHarness{t: t, db: db, queries: sqlc.New(db)}
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	mux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		h.appHits.Add(1)
		if h.appFail.Load() {
			_, _ = w.Write([]byte(`{"errcode":40001,"errmsg":"app failed"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","msgid":"msg-app"}`))
	})
	mux.HandleFunc("/cgi-bin/message/update_template_card", func(w http.ResponseWriter, r *http.Request) {
		h.appHits.Add(1)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	})
	h.appSrv = httptest.NewServer(mux)
	t.Cleanup(h.appSrv.Close)
	h.botSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.botHits.Add(1)
		_, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(h.botSrv.Close)

	notify.WeComAPIBase = h.appSrv.URL
	t.Cleanup(func() { notify.WeComAPIBase = "" })

	hash, err := auth.HashPassword("pass")
	if err != nil {
		t.Fatal(err)
	}
	user, err := h.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Username: "alice", PasswordHash: hash, DisplayName: "Alice", Role: "member",
		WecomUserid: pgtype.Text{String: "zhangsan", Valid: true},
		Phone:       pgtype.Text{String: "13800000000", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.userID = user.ID

	appID := h.insertChannel("wecom-app", "wecom_app", map[string]string{
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	botID := h.insertChannel("wecom-bot", "wecom_bot", map[string]string{"webhook_url": h.botSrv.URL})

	policy, err := h.queries.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name: "p", AckTimeoutSeconds: 1800, AckEscalateSeconds: 900, LoopLastLevel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.policyID = policy.ID
	if _, err := db.Exec(ctx, `update escalation_policies set app_channel_id = $2, group_channel_id = $3 where id = $1`, policy.ID, appID, botID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateEscalationStep(ctx, sqlc.CreateEscalationStepParams{
		PolicyID: policy.ID, StepOrder: 1, WaitSeconds: 300, TargetType: "user", TargetID: user.ID,
	}); err != nil {
		t.Fatal(err)
	}
	svc, err := h.queries.CreateService(ctx, sqlc.CreateServiceParams{
		Name: "checkout", EscalationPolicyID: policy.ID, AggregateWindowSeconds: 300, IgnoreLabels: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.serviceID = svc.ID

	h.sender = deliver.NewSender(db, []byte(testMasterKey))
	h.sender.RetryDelays = []time.Duration{0, 0, 0}
	h.engine = escalate.NewEngine(db)
	h.engine.SetNotifier(h.sender)
	return h
}

func (h *sendHarness) insertChannel(name, typ string, secret map[string]string) pgtype.UUID {
	h.t.Helper()
	raw, _ := json.Marshal(secret)
	ct, suffix, err := crypto.Encrypt([]byte(testMasterKey), string(raw))
	if err != nil {
		h.t.Fatal(err)
	}
	var id pgtype.UUID
	if err := h.db.QueryRow(context.Background(), `
		insert into notification_channels (name, type, secret_ciphertext, secret_suffix, enabled)
		values ($1, $2, $3, $4, true) returning id
	`, name, typ, ct, suffix).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *sendHarness) createIncident() string {
	h.t.Helper()
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	inc, err := h.queries.CreateIncident(context.Background(), sqlc.CreateIncidentParams{
		ServiceID: h.serviceID, Fingerprint: "fp-" + time.Now().Format("150405.000000"),
		Title: "checkout down", Severity: "P1", Status: "Triggered", OccurrenceCount: 1,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return formatTestUUID(inc.ID)
}

func formatTestUUID(id pgtype.UUID) string {
	b := id.Bytes
	const hexdigits = "0123456789abcdef"
	buf := make([]byte, 36)
	hex := func(dst []byte, src []byte) {
		for i, v := range src {
			dst[i*2] = hexdigits[v>>4]
			dst[i*2+1] = hexdigits[v&0x0f]
		}
	}
	hex(buf[0:8], b[0:4])
	buf[8] = '-'
	hex(buf[9:13], b[4:6])
	buf[13] = '-'
	hex(buf[14:18], b[6:8])
	buf[18] = '-'
	hex(buf[19:23], b[8:10])
	buf[23] = '-'
	hex(buf[24:36], b[10:16])
	return string(buf)
}

func TestQueuedNotifyDoesNotSendForSuppressedIncident(t *testing.T) {
	h := newSendHarness(t)
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := h.db.QueryRow(context.Background(), `select count(*) from jobs where kind = 'notify' and payload->>'incident_id' = $1`, id).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending == 0 {
		t.Fatal("expected a queued notify job before suppression")
	}
	if _, err := h.db.Exec(context.Background(), `update incidents set status = 'Suppressed', version = version + 1 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.appHits.Load() != 0 {
		t.Fatal("queued notify must not send an app message after the incident is Suppressed")
	}
	if h.botHits.Load() != 0 {
		t.Fatal("queued notify must not send a group message after the incident is Suppressed")
	}
}

func TestAdminFallbackSendsWhenOnlyBuiltinPolicyHasChannels(t *testing.T) {
	h := newSendHarness(t)
	ctx := context.Background()
	hash, err := auth.HashPassword("pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Username: "admin", PasswordHash: hash, DisplayName: "Admin", Role: "admin",
		WecomUserid: pgtype.Text{String: "adminwx", Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	var appID, botID pgtype.UUID
	if err := h.db.QueryRow(ctx, `select app_channel_id, group_channel_id from escalation_policies where id = $1`, h.policyID).Scan(&appID, &botID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = null, group_channel_id = null where id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `delete from escalation_steps where policy_id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}

	builtin, err := h.queries.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name: "admin-only", AckTimeoutSeconds: 1800, AckEscalateSeconds: 900, LoopLastLevel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.MarkEscalationPolicyBuiltin(ctx, builtin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = $2, group_channel_id = $3 where id = $1`, builtin.ID, appID, botID); err != nil {
		t.Fatal(err)
	}

	id := h.createIncident()
	if err := h.engine.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.appHits.Load() == 0 && h.botHits.Load() == 0 {
		t.Fatal("admin fallback must send when only the builtin policy has channels")
	}
}

func TestAdminFallbackGroupStatusFollowUpUsesBuiltinChannel(t *testing.T) {
	h := newSendHarness(t)
	ctx := context.Background()
	hash, err := auth.HashPassword("pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Username: "admin", PasswordHash: hash, DisplayName: "Admin", Role: "admin",
		WecomUserid: pgtype.Text{String: "adminwx", Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	var appID, botID pgtype.UUID
	if err := h.db.QueryRow(ctx, `select app_channel_id, group_channel_id from escalation_policies where id = $1`, h.policyID).Scan(&appID, &botID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = null, group_channel_id = null where id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `delete from escalation_steps where policy_id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}

	builtin, err := h.queries.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name: "admin-only", AckTimeoutSeconds: 1800, AckEscalateSeconds: 900, LoopLastLevel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.MarkEscalationPolicyBuiltin(ctx, builtin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = $2, group_channel_id = $3 where id = $1`, builtin.ID, appID, botID); err != nil {
		t.Fatal(err)
	}

	id := h.createIncident()
	if err := h.engine.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() == 0 {
		t.Fatal("admin fallback must send via the builtin group channel")
	}

	botBefore := h.botHits.Load()
	if _, err := h.db.Exec(ctx, `update incidents set status = 'Acknowledged', version = version + 1 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.sender.SyncIncident(ctx, id); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() <= botBefore {
		t.Fatal("status change must send group follow-up on the builtin channel used for admin fallback")
	}
}

func TestAdminFallbackGroupStatusFollowUpWithoutSuccessfulGroupDelivery(t *testing.T) {
	h := newSendHarness(t)
	ctx := context.Background()
	hash, err := auth.HashPassword("pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Username: "admin", PasswordHash: hash, DisplayName: "Admin", Role: "admin",
		WecomUserid: pgtype.Text{String: "adminwx", Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	var appID, botID pgtype.UUID
	if err := h.db.QueryRow(ctx, `select app_channel_id, group_channel_id from escalation_policies where id = $1`, h.policyID).Scan(&appID, &botID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = null, group_channel_id = null where id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `delete from escalation_steps where policy_id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}

	builtin, err := h.queries.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name: "admin-only", AckTimeoutSeconds: 1800, AckEscalateSeconds: 900, LoopLastLevel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.MarkEscalationPolicyBuiltin(ctx, builtin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = $2, group_channel_id = $3 where id = $1`, builtin.ID, appID, botID); err != nil {
		t.Fatal(err)
	}

	id := h.createIncident()
	if err := h.engine.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() == 0 {
		t.Fatal("admin fallback must send via the builtin group channel")
	}
	var missingTarget int
	if err := h.db.QueryRow(ctx, `select count(*) from incident_events where incident_id = $1 and action = 'no_notify_target'`, id).Scan(&missingTarget); err != nil {
		t.Fatal(err)
	}
	if missingTarget == 0 {
		t.Fatal("admin fallback must record no_notify_target")
	}
	// 模拟群投递记录缺失：后续状态同步不能再依赖成功群投递，只能按管理员兜底证据回退内置群渠道。
	if _, err := h.db.Exec(ctx, `delete from notification_deliveries where incident_id = $1`, id); err != nil {
		t.Fatal(err)
	}

	botBefore := h.botHits.Load()
	if _, err := h.db.Exec(ctx, `update incidents set status = 'Acknowledged', version = version + 1 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.sender.SyncIncident(ctx, id); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() <= botBefore {
		t.Fatal("status change must still follow up on the builtin group channel after admin fallback even without a successful group delivery")
	}
}

func TestStatusSyncSkipsBuiltinGroupWhenNotifyTargetResolved(t *testing.T) {
	h := newSendHarness(t)
	ctx := context.Background()

	var appID, botID pgtype.UUID
	if err := h.db.QueryRow(ctx, `select app_channel_id, group_channel_id from escalation_policies where id = $1`, h.policyID).Scan(&appID, &botID); err != nil {
		t.Fatal(err)
	}
	// 服务策略保留升级步骤（能解析到通知对象），但清空渠道，模拟“有人可通知、策略却没配渠道”。
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = null, group_channel_id = null where id = $1`, h.policyID); err != nil {
		t.Fatal(err)
	}

	builtin, err := h.queries.CreateEscalationPolicy(ctx, sqlc.CreateEscalationPolicyParams{
		Name: "admin-only", AckTimeoutSeconds: 1800, AckEscalateSeconds: 900, LoopLastLevel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.queries.MarkEscalationPolicyBuiltin(ctx, builtin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(ctx, `update escalation_policies set app_channel_id = $2, group_channel_id = $3 where id = $1`, builtin.ID, appID, botID); err != nil {
		t.Fatal(err)
	}

	id := h.createIncident()
	if err := h.engine.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() != 0 {
		t.Fatal("send must not post a group message when the service policy has no channels and a notify target was resolved")
	}
	var missingTarget int
	if err := h.db.QueryRow(ctx, `select count(*) from incident_events where incident_id = $1 and action = 'no_notify_target'`, id).Scan(&missingTarget); err != nil {
		t.Fatal(err)
	}
	if missingTarget != 0 {
		t.Fatal("resolved notify target must not record no_notify_target")
	}

	botBefore := h.botHits.Load()
	if _, err := h.db.Exec(ctx, `update incidents set status = 'Acknowledged', version = version + 1 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.sender.SyncIncident(ctx, id); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() != botBefore {
		t.Fatal("status sync must not post a builtin-group follow-up when admin fallback did not happen")
	}
}

func TestNotifyJobSendsAppThenGroup(t *testing.T) {
	h := newSendHarness(t)
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.appHits.Load() == 0 {
		t.Fatal("expected app channel send")
	}
	if h.botHits.Load() == 0 {
		t.Fatal("expected group bot send")
	}
	var n int
	if err := h.db.QueryRow(context.Background(), `select count(*) from jobs where kind = 'notify'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("notify jobs remaining = %d", n)
	}
}

func TestAppFailureFallsBackToGroupBot(t *testing.T) {
	h := newSendHarness(t)
	h.appFail.Store(true)
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.botHits.Load() == 0 {
		t.Fatal("expected group fallback after app failure")
	}
	var detail string
	if err := h.db.QueryRow(context.Background(), `
		select detail::text from incident_events
		where incident_id = $1 and action in ('notify_failed', 'notify_fallback', 'notified')
		order by created_at desc limit 5
	`, id).Scan(&detail); err != nil {
		// look at any event mentioning app failure
	}
	rows, err := h.db.Query(context.Background(), `select action, detail::text from incident_events where incident_id = $1`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var action, d string
		if err := rows.Scan(&action, &d); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(d, "app failed") || strings.Contains(d, "40001") || action == "notify_fallback" {
			found = true
		}
	}
	if !found {
		t.Fatal("app failure reason was not recorded")
	}
}

func TestUnboundUserStillGetsGroupMention(t *testing.T) {
	h := newSendHarness(t)
	if _, err := h.db.Exec(context.Background(), `update users set wecom_userid = null where id = $1`, h.userID); err != nil {
		t.Fatal(err)
	}
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.appHits.Load() != 0 {
		t.Fatal("unbound user should not receive app DM")
	}
	if h.botHits.Load() == 0 {
		t.Fatal("unbound user should still be mentioned by group bot")
	}
}

func TestNotifyRetriesThenWritesTimeline(t *testing.T) {
	h := newSendHarness(t)
	h.appFail.Store(true)
	h.botSrv.Close()
	h.botSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.botHits.Add(1)
		_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"bot failed"}`))
	}))
	t.Cleanup(h.botSrv.Close)
	if _, err := h.db.Exec(context.Background(), `
		update notification_channels set secret_ciphertext = $1, secret_suffix = $2
		where type = 'wecom_bot'
	`, mustEncrypt(t, map[string]string{"webhook_url": h.botSrv.URL}), "xxxx"); err != nil {
		t.Fatal(err)
	}

	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := h.db.Exec(context.Background(), `update jobs set run_at = now() - interval '1 second' where kind = 'notify'`); err != nil {
			t.Fatal(err)
		}
		if err := h.engine.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := h.db.QueryRow(context.Background(), `
		select count(*) from incident_events where incident_id = $1 and action = 'notify_failed'
	`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("final notify failure must write timeline")
	}
}

func TestStatusChangeUpdatesAppCardAndGroupFollowUp(t *testing.T) {
	h := newSendHarness(t)
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	appBefore := h.appHits.Load()
	botBefore := h.botHits.Load()
	if _, err := h.db.Exec(context.Background(), `update incidents set status = 'Acknowledged', version = version + 1 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.sender.SyncIncident(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if h.appHits.Load() <= appBefore {
		t.Fatal("status change without stored response_code must still update recipient with a replacement card")
	}
	if h.botHits.Load() <= botBefore {
		t.Fatal("expected group status follow-up")
	}
}

func TestStatusChangeUpdatesAppCardWhenResponseCodeStored(t *testing.T) {
	h := newSendHarness(t)
	var gotResponseCode string
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	mux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		h.appHits.Add(1)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","msgid":"msg-app"}`))
	})
	mux.HandleFunc("/cgi-bin/message/update_template_card", func(w http.ResponseWriter, r *http.Request) {
		h.appHits.Add(1)
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		gotResponseCode, _ = payload["response_code"].(string)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	})
	h.appSrv.Close()
	h.appSrv = httptest.NewServer(mux)
	t.Cleanup(h.appSrv.Close)
	notify.WeComAPIBase = h.appSrv.URL

	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		update notification_deliveries set response_code = 'callback-resp-1'
		where incident_id = $1
	`, id); err != nil {
		t.Fatal(err)
	}
	appBefore := h.appHits.Load()
	if _, err := h.db.Exec(context.Background(), `update incidents set status = 'Acknowledged', version = version + 1 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.sender.SyncIncident(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if h.appHits.Load() <= appBefore {
		t.Fatal("expected app card update when response_code is stored")
	}
	if gotResponseCode != "callback-resp-1" {
		t.Fatalf("update response_code = %q, want callback-resp-1", gotResponseCode)
	}
	if gotResponseCode == "msg-app" {
		t.Fatal("msgid must not be sent as response_code")
	}
}

func TestFeishuUnboundUserWithPhoneIsMentioned(t *testing.T) {
	h := newSendHarness(t)
	var got string
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		h.botHits.Add(1)
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	t.Cleanup(bot.Close)
	if _, err := h.db.Exec(context.Background(), `update notification_channels set type = 'feishu_bot', secret_ciphertext = $1 where type = 'wecom_bot'`, mustEncrypt(t, map[string]string{"webhook_url": bot.URL})); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `update users set wecom_userid = null, feishu_open_id = null, phone = '13900000000' where id = $1`, h.userID); err != nil {
		t.Fatal(err)
	}
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "13900000000") || (!strings.Contains(got, "<at ") && !strings.Contains(got, `\u003cat `)) {
		t.Fatalf("unbound feishu user with phone must be @-mentioned, payload %s", got)
	}
}

func TestFeishuUnboundUserWithoutAtIdentityWritesTimeline(t *testing.T) {
	h := newSendHarness(t)
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.botHits.Add(1)
		_, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	t.Cleanup(bot.Close)
	if _, err := h.db.Exec(context.Background(), `update notification_channels set type = 'feishu_bot', secret_ciphertext = $1 where type = 'wecom_bot'`, mustEncrypt(t, map[string]string{"webhook_url": bot.URL})); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `update users set wecom_userid = null, feishu_open_id = null, phone = null, display_name = 'NoAt' where id = $1`, h.userID); err != nil {
		t.Fatal(err)
	}
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.QueryRow(context.Background(), `
		select count(*) from incident_events
		where incident_id = $1 and (action = 'mention_failed' or detail::text like '%could not be @%' or detail::text like '%mention%')
	`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("unbound feishu user without at-able identity must be recorded on the timeline")
	}
}

func TestAutoResolveSyncsAppCardAndGroupFollowUp(t *testing.T) {
	h := newSendHarness(t)
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var fingerprint string
	if err := h.db.QueryRow(context.Background(), `select fingerprint from incidents where id = $1`, id).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	integrationID := h.insertIntegration()
	alertID := h.insertAlert(integrationID, fingerprint, "firing")
	if _, err := h.db.Exec(context.Background(), `insert into incident_alerts (incident_id, alert_id) values ($1, $2)`, id, alertID); err != nil {
		t.Fatal(err)
	}
	resolvedID := h.insertAlert(integrationID, fingerprint, "resolved")
	botBefore := h.botHits.Load()
	appBefore := h.appHits.Load()
	if err := h.queueEnqueueProcess(resolvedID); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := h.db.QueryRow(context.Background(), `select status from incidents where id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "Resolved" {
		t.Fatalf("status = %s, want Resolved", status)
	}
	if h.botHits.Load() <= botBefore {
		t.Fatal("auto-resolve must send group status follow-up")
	}
	if h.appHits.Load() <= appBefore {
		t.Fatal("auto-resolve must update sent app cards")
	}
}

func TestSilenceSuppressAndLiftSyncCards(t *testing.T) {
	h := newSendHarness(t)
	id := h.createIncident()
	if err := h.engine.Start(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var fingerprint string
	if err := h.db.QueryRow(context.Background(), `select fingerprint from incidents where id = $1`, id).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(context.Background(), `
		insert into silences (service_id, matchers, starts_at, ends_at, created_by, comment)
		select $1, '{"alertname":"HighError"}'::jsonb, now() - interval '1 minute', now() + interval '1 hour', id, 'mute'
		from users where id = $2
	`, h.serviceID, h.userID); err != nil {
		t.Fatal(err)
	}
	integrationID := h.insertIntegration()
	seedID := h.insertAlertLabeled(integrationID, fingerprint, "firing", `{"alertname":"HighError"}`)
	if _, err := h.db.Exec(context.Background(), `insert into incident_alerts (incident_id, alert_id) values ($1, $2)`, id, seedID); err != nil {
		t.Fatal(err)
	}
	firingID := h.insertAlertLabeled(integrationID, fingerprint, "firing", `{"alertname":"HighError"}`)
	botBefore := h.botHits.Load()
	if err := h.queueEnqueueProcess(firingID); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := h.db.QueryRow(context.Background(), `select status from incidents where id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "Suppressed" {
		t.Fatalf("status = %s, want Suppressed", status)
	}
	if h.botHits.Load() <= botBefore {
		t.Fatal("silence suppress must send group status follow-up")
	}

	if _, err := h.db.Exec(context.Background(), `update silences set ends_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	botBefore = h.botHits.Load()
	if err := h.engine.HandleJob(context.Background(), jobsJob("lift_silence")); err != nil {
		t.Fatal(err)
	}
	if err := h.db.QueryRow(context.Background(), `select status from incidents where id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "Triggered" {
		t.Fatalf("status = %s, want Triggered after lift", status)
	}
	if h.botHits.Load() <= botBefore {
		t.Fatal("silence lift must send group status follow-up")
	}
}

func jobsJob(kind string) jobs.Job {
	return jobs.Job{Kind: kind, Payload: []byte(`{}`)}
}

func (h *sendHarness) insertIntegration() pgtype.UUID {
	h.t.Helper()
	var id pgtype.UUID
	if err := h.db.QueryRow(context.Background(), `
		insert into integrations (name, type, key_hash, key_suffix, enabled)
		values ('hook', 'webhook', 'hash', 'hash', true) returning id
	`).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *sendHarness) insertAlert(integrationID pgtype.UUID, fingerprint, status string) string {
	return h.insertAlertLabeled(integrationID, fingerprint, status, `{"alertname":"HighError"}`)
}

func (h *sendHarness) insertAlertLabeled(integrationID pgtype.UUID, fingerprint, status, labels string) string {
	h.t.Helper()
	var id pgtype.UUID
	if err := h.db.QueryRow(context.Background(), `
		insert into alerts (integration_id, fingerprint, service_id, title, severity, status, labels, annotations, starts_at, last_seen_at)
		values ($1, $2, $3, 'checkout down', 'P1', $4, $5::jsonb, '{}'::jsonb, now(), now())
		returning id
	`, integrationID, fingerprint, h.serviceID, status, labels).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return formatTestUUID(id)
}

func (h *sendHarness) queueEnqueueProcess(alertID string) error {
	_, err := h.db.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values ('process_alert', $1::jsonb, now() - interval '1 second', $2)
	`, `{"alert_id":"`+alertID+`"}`, "process_alert:"+alertID)
	return err
}

func mustEncrypt(t *testing.T, secret map[string]string) []byte {
	t.Helper()
	raw, _ := json.Marshal(secret)
	ct, _, err := crypto.Encrypt([]byte(testMasterKey), string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return ct
}

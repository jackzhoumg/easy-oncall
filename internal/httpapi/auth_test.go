package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/config"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const testDBLockKey = 87236401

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

const testDSNEnv = "EASYONCALL_DATABASE_URL"

type testServer struct {
	Handler       http.Handler
	DB            *store.DB
	CookieName    string
	AdminPolicyID string
}

type jsonResult struct {
	Code   int
	Header http.Header
	Body   *bytes.Buffer
}

func newTestServer(t *testing.T) *testServer {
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
	if err := resetOIDCSettings(ctx, db); err != nil {
		t.Fatal(err)
	}

	hash, err := auth.HashPassword("admin-pass")
	if err != nil {
		t.Fatal(err)
	}
	q := sqlc.New(db)
	if _, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Username:     "admin",
		PasswordHash: hash,
		DisplayName:  "Admin",
		Role:         "admin",
		WecomUserid:  pgtype.Text{},
		FeishuOpenID: pgtype.Text{},
		Phone:        pgtype.Text{},
	}); err != nil {
		t.Fatal(err)
	}

	memberHash, err := auth.HashPassword("member-pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Username:     "member",
		PasswordHash: memberHash,
		DisplayName:  "Member",
		Role:         "member",
		WecomUserid:  pgtype.Text{},
		FeishuOpenID: pgtype.Text{},
		Phone:        pgtype.Text{},
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		HTTPAddr:          ":0",
		DatabaseURL:       dsn,
		MasterKey:         "0123456789abcdef0123456789abcdef",
		SessionCookieName: "easy_oncall_session",
	}
	srv := New(cfg, db)
	if err := srv.BootstrapDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if err := srv.BootstrapProbeDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	var policyID pgtype.UUID
	if err := db.QueryRow(ctx, `select escalation_policy_id from services where name = 'unrouted'`).Scan(&policyID); err != nil {
		t.Fatal(err)
	}
	return &testServer{
		Handler:       srv.Handler(),
		DB:            db,
		CookieName:    cfg.SessionCookieName,
		AdminPolicyID: formatUUID(policyID),
	}
}

func doJSON(t *testing.T, srv *testServer, cookie, method, path string, body any) jsonResult {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: srv.CookieName, Value: cookie})
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	return jsonResult{Code: rec.Code, Header: rec.Header(), Body: rec.Body}
}

func login(t *testing.T, srv *testServer, username, password string) string {
	t.Helper()
	res := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": username,
		"password": password,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("login status %d body %s", res.Code, res.Body.String())
	}
	c := sessionCookie(t, res, srv.CookieName)
	return c.Value
}

func sessionCookie(t *testing.T, res jsonResult, name string) *http.Cookie {
	t.Helper()
	resp := http.Response{Header: res.Header}
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("missing cookie %s", name)
	return nil
}

func TestLoginSuccessSetsSessionCookie(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "admin",
		"password": "admin-pass",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}

	var body struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		Role        string `json:"role"`
		DisplayName string `json:"display_name"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ID == "" || body.Username != "admin" || body.Role != "admin" || body.DisplayName != "Admin" {
		t.Fatalf("unexpected body %+v", body)
	}

	c := sessionCookie(t, res, "easy_oncall_session")
	if c.Value == "" {
		t.Fatal("empty session cookie")
	}
	if !c.HttpOnly {
		t.Fatal("cookie must be HttpOnly")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v, want Lax", c.SameSite)
	}
	if c.MaxAge != int((12 * time.Hour).Seconds()) {
		if c.Expires.IsZero() || time.Until(c.Expires) < 11*time.Hour || time.Until(c.Expires) > 13*time.Hour {
			t.Fatalf("cookie expiry MaxAge=%d Expires=%v, want 12h", c.MaxAge, c.Expires)
		}
	}

	var stored string
	if err := srv.DB.QueryRow(context.Background(), `select token_hash from sessions`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == c.Value {
		t.Fatal("sessions.token_hash must not store the plaintext cookie token")
	}
	if stored != auth.HashToken(c.Value) {
		t.Fatal("sessions.token_hash must be SHA256 of the cookie token")
	}
}

func TestLoginInvalidCredentials(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "admin",
		"password": "wrong",
	})
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", res.Code)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error != "invalid_credentials" {
		t.Fatalf("error = %q", body.Error)
	}
}

func TestLoginUnknownUsername(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "nobody",
		"password": "admin-pass",
	})
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", res.Code)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error != "invalid_credentials" {
		t.Fatalf("error = %q", body.Error)
	}
}

func TestLoginUnknownUsernameRunsBcrypt(t *testing.T) {
	srv := newTestServer(t)

	start := time.Now()
	wrongPass := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "admin",
		"password": "wrong",
	})
	wrongPassElapsed := time.Since(start)
	if wrongPass.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password got %d", wrongPass.Code)
	}

	start = time.Now()
	unknown := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "nobody",
		"password": "wrong",
	})
	unknownElapsed := time.Since(start)
	if unknown.Code != http.StatusUnauthorized {
		t.Fatalf("unknown username got %d", unknown.Code)
	}

	// bcrypt cost 12 is hundreds of milliseconds; skipping it makes unknown-user
	// login orders of magnitude faster and leaks whether the username exists.
	if unknownElapsed < wrongPassElapsed/3 {
		t.Fatalf("unknown username login too fast (%v vs wrong password %v); bcrypt likely skipped", unknownElapsed, wrongPassElapsed)
	}
}

func TestBootstrapAdminCreatesAdminWhenMissing(t *testing.T) {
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
	if err := resetOIDCSettings(ctx, db); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EASYONCALL_BOOTSTRAP_ADMIN_PASSWORD", "admin-pass")
	cfg := config.Config{
		DatabaseURL:       dsn,
		MasterKey:         "0123456789abcdef0123456789abcdef",
		SessionCookieName: "easy_oncall_session",
	}
	srv := New(cfg, db)
	if err := srv.BootstrapAdmin(ctx); err != nil {
		t.Fatal(err)
	}

	ts := &testServer{Handler: srv.Handler(), DB: db, CookieName: cfg.SessionCookieName}
	res := doJSON(t, ts, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "admin",
		"password": "admin-pass",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("bootstrap login got %d body %s", res.Code, res.Body.String())
	}
}

func TestMeReturnsCurrentSessionUser(t *testing.T) {
	srv := newTestServer(t)
	cookie := login(t, srv, "admin", "admin-pass")

	res := doJSON(t, srv, cookie, http.MethodGet, "/api/v1/me", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}

	var body struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		Role        string `json:"role"`
		DisplayName string `json:"display_name"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ID == "" || body.Username != "admin" || body.Role != "admin" || body.DisplayName != "Admin" {
		t.Fatalf("unexpected body %+v", body)
	}
}

func TestMeUnauthorizedWithoutCookie(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", http.MethodGet, "/api/v1/me", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error != "unauthorized" {
		t.Fatalf("error = %q", body.Error)
	}
}

func TestMeUnauthorizedWithInvalidCookie(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "not-a-session", http.MethodGet, "/api/v1/me", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestLogoutClearsSessionAndCookie(t *testing.T) {
	srv := newTestServer(t)
	cookie := login(t, srv, "admin", "admin-pass")

	res := doJSON(t, srv, cookie, http.MethodPost, "/api/v1/logout", nil)
	if res.Code != http.StatusNoContent {
		t.Fatalf("logout got %d body %s", res.Code, res.Body.String())
	}

	cleared := sessionCookie(t, res, srv.CookieName)
	if cleared.Value != "" || cleared.MaxAge >= 0 {
		t.Fatalf("logout must expire the session cookie, got value=%q maxAge=%d", cleared.Value, cleared.MaxAge)
	}

	me := doJSON(t, srv, cookie, http.MethodGet, "/api/v1/me", nil)
	if me.Code != http.StatusUnauthorized {
		t.Fatalf("old session must stop working after logout, got %d body %s", me.Code, me.Body.String())
	}
}

func TestLogoutWithoutCookieStillSucceeds(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", http.MethodPost, "/api/v1/logout", nil)
	if res.Code != http.StatusNoContent {
		t.Fatalf("logout without cookie got %d body %s", res.Code, res.Body.String())
	}
}

// resetOIDCSettings 把单点登录配置恢复成迁移默认值。oidc_settings 是单行表，truncate users 不会清掉它。
func resetOIDCSettings(ctx context.Context, db *store.DB) error {
	_, err := db.Exec(ctx, `
		insert into oidc_settings (id) values (true)
		on conflict (id) do update set
		  enabled = false,
		  issuer = '',
		  client_id = '',
		  client_secret_ciphertext = null,
		  email_claim = 'email',
		  username_claim = 'preferred_username',
		  phone_claim = 'phone_number',
		  subject_claim = 'sub',
		  scopes = array['openid', 'profile', 'email', 'phone'],
		  auto_create = false,
		  force_sso = false,
		  sync_roles = false,
		  role_claim = 'roles',
		  default_roles = '{}',
		  sync_teams = false,
		  team_claim = 'teams',
		  default_team_ids = '{}',
		  updated_at = now()`)
	return err
}

func TestMeSessionLookupFailureIsNotUnauthorized(t *testing.T) {
	srv := newTestServer(t)
	cookie := login(t, srv, "admin", "admin-pass")

	srv.DB.Close()

	res := doJSON(t, srv, cookie, http.MethodGet, "/api/v1/me", nil)
	if res.Code == http.StatusUnauthorized {
		t.Fatalf("session lookup failure must not look like logout, got 401 body %s", res.Body.String())
	}
	if res.Code < 500 {
		t.Fatalf("got %d body %s, want 5xx", res.Code, res.Body.String())
	}
}

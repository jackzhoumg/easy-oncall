package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// doBearer 用 Authorization Bearer 调管理 API，模拟 Terraform / Operator。
func doBearer(t *testing.T, srv *testServer, token, method, path string, body any) jsonResult {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	return jsonResult{Code: rec.Code, Header: rec.Header(), Body: rec.Body}
}

func TestAPITokenCreatesServiceAndIgnoresProbeBearer(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")

	created := doJSON(t, srv, admin, http.MethodPost, "/api/v1/tokens", map[string]any{"name": "terraform"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create token %d %s", created.Code, created.Body.String())
	}
	var tok struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	if tok.Token == "" {
		t.Fatal("plaintext token missing")
	}

	listed := doJSON(t, srv, admin, http.MethodGet, "/api/v1/tokens", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list tokens %d %s", listed.Code, listed.Body.String())
	}
	if bytes.Contains(listed.Body.Bytes(), []byte(tok.Token)) {
		t.Fatal("list must not echo plaintext token")
	}

	svc := doBearer(t, srv, tok.Token, http.MethodPost, "/api/v1/services", map[string]any{
		"name": "checkout", "escalation_policy_id": srv.AdminPolicyID,
	})
	if svc.Code != http.StatusCreated {
		t.Fatalf("bearer create service %d %s", svc.Code, svc.Body.String())
	}

	member := login(t, srv, "member", "member-pass")
	denied := doJSON(t, srv, member, http.MethodPost, "/api/v1/tokens", map[string]any{"name": "nope"})
	if denied.Code != http.StatusForbidden {
		t.Fatalf("member create token got %d", denied.Code)
	}

	// Probe 的 Bearer 不是用户令牌，管理接口必须 401，且中间件不能 500。
	probe := doBearer(t, srv, "not-an-api-token", http.MethodGet, "/api/v1/services", nil)
	if probe.Code != http.StatusUnauthorized {
		t.Fatalf("unknown bearer got %d %s", probe.Code, probe.Body.String())
	}

	jobs := doBearer(t, srv, "not-an-api-token", http.MethodGet, "/api/v1/probes/jobs", nil)
	if jobs.Code != http.StatusUnauthorized {
		t.Fatalf("probe jobs unknown bearer got %d", jobs.Code)
	}

	del := doJSON(t, srv, admin, http.MethodDelete, "/api/v1/tokens/"+tok.ID, nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete token %d %s", del.Code, del.Body.String())
	}
	after := doBearer(t, srv, tok.Token, http.MethodGet, "/api/v1/me", nil)
	if after.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token got %d", after.Code)
	}
}

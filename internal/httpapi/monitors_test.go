package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/escalate"
)

func TestMemberCannotCreateMonitor(t *testing.T) {
	srv := newTestServer(t)
	cookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, cookie, "POST", "/api/v1/monitors", map[string]any{"name": "api"})
	if res.Code != http.StatusForbidden {
		t.Fatalf("got %d", res.Code)
	}
}

func TestProbeRegisterTokenIsOneTime(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, admin, "POST", "/api/v1/probes", map[string]any{
		"name": "eks-prod", "location": "internal",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create probe %d %s", created.Code, created.Body.String())
	}
	var probe struct {
		RegisterToken string `json:"register_token"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &probe); err != nil {
		t.Fatal(err)
	}
	first := doJSON(t, srv, "", "POST", "/api/v1/probes/register", map[string]any{"token": probe.RegisterToken})
	if first.Code != http.StatusOK {
		t.Fatalf("register %d %s", first.Code, first.Body.String())
	}
	second := doJSON(t, srv, "", "POST", "/api/v1/probes/register", map[string]any{"token": probe.RegisterToken})
	if second.Code != http.StatusUnauthorized {
		t.Fatalf("reuse token got %d", second.Code)
	}
}

func TestHeartbeatCreatesAndAcceptsBeat(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")
	svc := createService(t, srv, admin)
	created := doJSON(t, srv, admin, "POST", "/api/v1/monitors", map[string]any{
		"name": "cron", "type": "heartbeat", "service_id": svc, "severity": "P2",
		"interval_seconds": 30, "spec": map[string]any{},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create monitor %d %s", created.Code, created.Body.String())
	}
	var mon struct {
		HeartbeatToken string `json:"heartbeat_token"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &mon); err != nil {
		t.Fatal(err)
	}
	beat := doJSON(t, srv, "", "POST", "/api/v1/heartbeats/"+mon.HeartbeatToken, nil)
	if beat.Code != http.StatusOK {
		t.Fatalf("beat %d %s", beat.Code, beat.Body.String())
	}
}

func TestPublicStatusPageRequiresPublicFlag(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, admin, "POST", "/api/v1/status-pages", map[string]any{
		"name": "core", "public": false, "monitor_ids": []string{},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create page %d %s", created.Code, created.Body.String())
	}
	var page struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	hidden := doJSON(t, srv, "", "GET", "/api/v1/public/status-pages/"+page.Slug, nil)
	if hidden.Code != http.StatusNotFound {
		t.Fatalf("private page got %d", hidden.Code)
	}
	updated := doJSON(t, srv, admin, "PUT", "/api/v1/status-pages/"+page.ID, map[string]any{
		"name": "core", "public": true, "monitor_ids": []string{},
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("publish %d %s", updated.Code, updated.Body.String())
	}
	open := doJSON(t, srv, "", "GET", "/api/v1/public/status-pages/"+page.Slug, nil)
	if open.Code != http.StatusOK {
		t.Fatalf("public page %d %s", open.Code, open.Body.String())
	}
}

func TestProbeJobsLastCheckedAtIsRFC3339(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")
	svc := createService(t, srv, admin)
	probeRes := doJSON(t, srv, admin, "POST", "/api/v1/probes", map[string]any{"name": "p-jobs", "location": "internal"})
	var probe struct {
		ID            string `json:"id"`
		RegisterToken string `json:"register_token"`
	}
	_ = json.Unmarshal(probeRes.Body.Bytes(), &probe)
	reg := doJSON(t, srv, "", "POST", "/api/v1/probes/register", map[string]any{"token": probe.RegisterToken})
	var cred struct {
		Credential string `json:"credential"`
	}
	_ = json.Unmarshal(reg.Body.Bytes(), &cred)
	monRes := doJSON(t, srv, admin, "POST", "/api/v1/monitors", map[string]any{
		"name": "jobs-api", "type": "http", "service_id": svc, "severity": "P2",
		"probe_ids": []string{probe.ID}, "spec": map[string]any{"url": "https://example.com"},
	})
	var mon struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(monRes.Body.Bytes(), &mon)
	checkedAt := time.Now().UTC().Format(time.RFC3339Nano)
	res := doProbeJSON(t, srv, cred.Credential, "POST", "/api/v1/probes/results", map[string]any{
		"results": []map[string]any{{"monitor_id": mon.ID, "ok": true, "latency_ms": 8, "checked_at": checkedAt}},
	})
	if res.Code != http.StatusOK {
		t.Fatalf("result %d %s", res.Code, res.Body.String())
	}
	jobs := doProbeJSON(t, srv, cred.Credential, "GET", "/api/v1/probes/jobs", nil)
	if jobs.Code != http.StatusOK {
		t.Fatalf("jobs %d %s", jobs.Code, jobs.Body.String())
	}
	var payload struct {
		Monitors []struct {
			LastCheckedAt string `json:"last_checked_at"`
		} `json:"monitors"`
	}
	if err := json.Unmarshal(jobs.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Monitors) != 1 || payload.Monitors[0].LastCheckedAt == "" {
		t.Fatalf("expected RFC3339 last_checked_at, got %s", jobs.Body.String())
	}
	if _, err := time.Parse(time.RFC3339Nano, payload.Monitors[0].LastCheckedAt); err != nil {
		t.Fatalf("last_checked_at %q: %v", payload.Monitors[0].LastCheckedAt, err)
	}
}

func TestMonitorDetailIncludesLatencyAndUptime(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")
	svc := createService(t, srv, admin)
	probeRes := doJSON(t, srv, admin, "POST", "/api/v1/probes", map[string]any{"name": "p-uptime", "location": "internal"})
	var probe struct {
		ID            string `json:"id"`
		RegisterToken string `json:"register_token"`
	}
	_ = json.Unmarshal(probeRes.Body.Bytes(), &probe)
	reg := doJSON(t, srv, "", "POST", "/api/v1/probes/register", map[string]any{"token": probe.RegisterToken})
	var cred struct {
		Credential string `json:"credential"`
	}
	_ = json.Unmarshal(reg.Body.Bytes(), &cred)
	monRes := doJSON(t, srv, admin, "POST", "/api/v1/monitors", map[string]any{
		"name": "uptime-api", "type": "http", "service_id": svc, "severity": "P2",
		"probe_ids": []string{probe.ID}, "spec": map[string]any{"url": "https://example.com"},
	})
	var mon struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(monRes.Body.Bytes(), &mon)

	now := time.Now().UTC()
	for i, ok := range []bool{true, true, false, true} {
		body := map[string]any{"results": []map[string]any{{
			"monitor_id": mon.ID, "ok": ok, "latency_ms": 20 + i, "error": map[bool]string{true: "", false: "timeout"}[ok],
			"checked_at": now.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano),
		}}}
		res := doProbeJSON(t, srv, cred.Credential, "POST", "/api/v1/probes/results", body)
		if res.Code != http.StatusOK {
			t.Fatalf("result %d %s", res.Code, res.Body.String())
		}
	}

	detail := doJSON(t, srv, admin, "GET", "/api/v1/monitors/"+mon.ID, nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("detail %d %s", detail.Code, detail.Body.String())
	}
	var payload struct {
		Uptime24h *float64 `json:"uptime_24h"`
		Heartbeat []struct {
			OK        bool  `json:"ok"`
			LatencyMS int32 `json:"latency_ms"`
		} `json:"heartbeat"`
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Uptime24h == nil || *payload.Uptime24h < 74 || *payload.Uptime24h > 76 {
		t.Fatalf("uptime_24h = %v", payload.Uptime24h)
	}
	if len(payload.Heartbeat) != 4 || payload.Heartbeat[0].LatencyMS != 20 || payload.Heartbeat[3].OK != true {
		t.Fatalf("heartbeat = %+v", payload.Heartbeat)
	}

	pageRes := doJSON(t, srv, admin, "POST", "/api/v1/status-pages", map[string]any{
		"name": "demo", "public": true, "monitor_ids": []string{mon.ID},
	})
	var page struct {
		Slug string `json:"slug"`
	}
	_ = json.Unmarshal(pageRes.Body.Bytes(), &page)
	pub := doJSON(t, srv, "", "GET", "/api/v1/public/status-pages/"+page.Slug, nil)
	if pub.Code != http.StatusOK || !bytes.Contains(pub.Body.Bytes(), []byte(`"uptime_24h"`)) || !bytes.Contains(pub.Body.Bytes(), []byte(`"last_latency_ms"`)) {
		t.Fatalf("public page %d %s", pub.Code, pub.Body.String())
	}
}

func TestConsecutiveFailuresCreateIncident(t *testing.T) {
	srv := newTestServer(t)
	admin := login(t, srv, "admin", "admin-pass")
	svc := createService(t, srv, admin)
	probeRes := doJSON(t, srv, admin, "POST", "/api/v1/probes", map[string]any{"name": "p1", "location": "internal"})
	var probe struct {
		ID            string `json:"id"`
		RegisterToken string `json:"register_token"`
	}
	_ = json.Unmarshal(probeRes.Body.Bytes(), &probe)
	reg := doJSON(t, srv, "", "POST", "/api/v1/probes/register", map[string]any{"token": probe.RegisterToken})
	var cred struct {
		Credential string `json:"credential"`
	}
	_ = json.Unmarshal(reg.Body.Bytes(), &cred)

	monRes := doJSON(t, srv, admin, "POST", "/api/v1/monitors", map[string]any{
		"name": "checkout", "type": "http", "service_id": svc, "severity": "P1",
		"probe_ids": []string{probe.ID}, "spec": map[string]any{"url": "https://example.com"},
	})
	var mon struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(monRes.Body.Bytes(), &mon)

	for i := 0; i < 3; i++ {
		body := map[string]any{"results": []map[string]any{{
			"monitor_id": mon.ID, "ok": false, "latency_ms": 12, "error": "timeout",
			"checked_at": time.Now().UTC().Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano),
		}}}
		res := doProbeJSON(t, srv, cred.Credential, "POST", "/api/v1/probes/results", body)
		if res.Code != http.StatusOK {
			t.Fatalf("result %d %s", res.Code, res.Body.String())
		}
	}

	engine := escalate.NewEngine(srv.DB)
	if _, err := engine.DrainOnce(t.Context(), 20); err != nil {
		t.Fatal(err)
	}
	list := doJSON(t, srv, admin, "GET", "/api/v1/incidents", nil)
	if list.Code != http.StatusOK || !bytes.Contains(list.Body.Bytes(), []byte("checkout")) {
		t.Fatalf("expected incident after 3 failures: %d %s", list.Code, list.Body.String())
	}
}

func createService(t *testing.T, srv *testServer, cookie string) string {
	t.Helper()
	res := doJSON(t, srv, cookie, "POST", "/api/v1/services", map[string]any{
		"name": "checkout", "escalation_policy_id": srv.AdminPolicyID,
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("service %d %s", res.Code, res.Body.String())
	}
	var svc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &svc)
	return svc.ID
}

func doProbeJSON(t *testing.T, srv *testServer, credential, method, path string, body any) jsonResult {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+credential)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	return jsonResult{Code: rec.Code, Header: rec.Header(), Body: rec.Body}
}

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebhookRejectsBadKey(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", "POST", "/api/v1/integrations/bad-key/webhook", map[string]any{
		"title": "x", "severity": "P1", "status": "firing",
	})
	if res.Code != 401 {
		t.Fatalf("got %d", res.Code)
	}
}

func TestWebhookIngestReturns500OnDatabaseError(t *testing.T) {
	srv := newTestServer(t)
	srv.DB.Close()
	res := doJSON(t, srv, "", "POST", "/api/v1/integrations/some-key/webhook", map[string]any{
		"title": "x", "severity": "P1", "status": "firing",
	})
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("got %d body %s, want 500", res.Code, res.Body.String())
	}
}

func TestMemberCannotCreateIntegration(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, memberCookie, "POST", "/api/v1/integrations", map[string]any{
		"name": "hook",
		"type": "webhook",
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestAdminIntegrationCRUDStoresHashAndSuffix(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/integrations", map[string]any{
		"name": "hook",
		"type": "webhook",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var body struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Type      string `json:"type"`
		Key       string `json:"key"`
		KeySuffix string `json:"key_suffix"`
		Enabled   bool   `json:"enabled"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ID == "" || body.Key == "" || body.Name != "hook" || body.Type != "webhook" || !body.Enabled {
		t.Fatalf("unexpected create body %+v", body)
	}
	if len(body.Key) < 4 || body.KeySuffix != body.Key[len(body.Key)-4:] {
		t.Fatalf("suffix %q key %q", body.KeySuffix, body.Key)
	}

	var storedHash, storedSuffix string
	if err := srv.DB.QueryRow(context.Background(), `select key_hash, key_suffix from integrations where id=$1`, body.ID).Scan(&storedHash, &storedSuffix); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body.Key))
	if storedHash != hex.EncodeToString(sum[:]) {
		t.Fatal("integrations.key_hash must be SHA256 of the plaintext key")
	}
	if storedHash == body.Key {
		t.Fatal("must not store plaintext key")
	}
	if storedSuffix != body.KeySuffix {
		t.Fatalf("stored suffix %q", storedSuffix)
	}

	listed := doJSON(t, srv, adminCookie, "GET", "/api/v1/integrations", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list got %d body %s", listed.Code, listed.Body.String())
	}
	var page struct {
		Items    []map[string]any `json:"items"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
		Total    int              `json:"total"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &page); err != nil {
		t.Fatalf("list must be paginated: %v body %s", err, listed.Body.String())
	}
	if page.Total < 1 || len(page.Items) < 1 {
		t.Fatalf("empty list %+v", page)
	}
	if _, ok := page.Items[0]["key"]; ok {
		t.Fatal("list must not return plaintext key")
	}

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/integrations/"+body.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}
	var detail map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if _, ok := detail["key"]; ok {
		t.Fatal("get must not return plaintext key")
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/integrations/"+body.ID, map[string]any{
		"name":    "hook-renamed",
		"enabled": false,
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update got %d body %s", updated.Code, updated.Body.String())
	}

	deleted := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/integrations/"+body.ID, nil)
	if deleted.Code != http.StatusNoContent && deleted.Code != http.StatusOK {
		t.Fatalf("delete got %d body %s", deleted.Code, deleted.Body.String())
	}
}

func TestAdminCanSendIntegrationTestEvent(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/integrations", map[string]any{
		"name": "hook-test",
		"type": "webhook",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	memberCookie := login(t, srv, "member", "member-pass")
	denied := doJSON(t, srv, memberCookie, "POST", "/api/v1/integrations/"+body.ID+"/test", map[string]any{})
	if denied.Code != http.StatusForbidden {
		t.Fatalf("member test got %d body %s", denied.Code, denied.Body.String())
	}

	tested := doJSON(t, srv, adminCookie, "POST", "/api/v1/integrations/"+body.ID+"/test", map[string]any{})
	if tested.Code != http.StatusOK {
		t.Fatalf("test got %d body %s", tested.Code, tested.Body.String())
	}
	var result struct {
		OK       bool `json:"ok"`
		Accepted int  `json:"accepted"`
	}
	if err := json.Unmarshal(tested.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Accepted < 1 {
		t.Fatalf("unexpected test result %+v body %s", result, tested.Body.String())
	}

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/integrations/"+body.ID, nil)
	var detail struct {
		WaitingFirstEvent bool   `json:"waiting_first_event"`
		LastEventAt       string `json:"last_event_at"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.WaitingFirstEvent || detail.LastEventAt == "" {
		t.Fatalf("test event should mark first event, got %+v", detail)
	}
}

func TestListIntegrationsOrdersByUpdatedAtDesc(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()

	olderRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/integrations", map[string]any{
		"name": "older-hook",
		"type": "webhook",
	})
	if olderRes.Code != http.StatusCreated {
		t.Fatalf("create older integration got %d body %s", olderRes.Code, olderRes.Body.String())
	}
	var older struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(olderRes.Body.Bytes(), &older); err != nil {
		t.Fatal(err)
	}

	newerRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/integrations", map[string]any{
		"name": "newer-hook",
		"type": "webhook",
	})
	if newerRes.Code != http.StatusCreated {
		t.Fatalf("create newer integration got %d body %s", newerRes.Code, newerRes.Body.String())
	}

	if _, err := srv.DB.Exec(ctx, `update integrations set updated_at = now() - interval '2 minutes' where id = $1`, older.ID); err != nil {
		t.Fatalf("integrations.updated_at missing: %v", err)
	}
	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/integrations/"+older.ID, map[string]any{
		"name": "older-hook-updated",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update older integration got %d body %s", updated.Code, updated.Body.String())
	}

	listed := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/integrations?page_size=1", nil))
	if listed.Page != 1 || listed.PageSize != 1 || listed.Total < 2 || len(listed.Items) != 1 {
		t.Fatalf("integrations page = %+v", listed)
	}
	if listed.Items[0]["id"] != older.ID {
		t.Fatalf("integrations not ordered by updated_at desc: first=%v want %s", listed.Items[0]["id"], older.ID)
	}
}

func TestWebhookIngestCreatesAlertAndProcessJob(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "webhook", "")

	start := time.Now()
	res := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"title":    "HighError",
		"severity": "critical",
		"status":   "firing",
		"service":  "unrouted",
		"event_id": "evt-1",
		"labels":   map[string]any{"job": "api"},
	})
	elapsed := time.Since(start)
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("ingest got %d body %s", res.Code, res.Body.String())
	}
	if elapsed > time.Second {
		t.Fatalf("ingest took %v, want under 1s", elapsed)
	}

	ctx := context.Background()
	var alertCount, jobCount, incidentCount int
	if err := srv.DB.QueryRow(ctx, `select count(*) from alerts`).Scan(&alertCount); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.QueryRow(ctx, `select count(*) from jobs where kind='process_alert'`).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.QueryRow(ctx, `select count(*) from incidents`).Scan(&incidentCount); err != nil {
		t.Fatal(err)
	}
	if alertCount != 1 {
		t.Fatalf("alerts=%d", alertCount)
	}
	if jobCount != 1 {
		t.Fatalf("process_alert jobs=%d", jobCount)
	}
	if incidentCount != 0 {
		t.Fatalf("ingest must not create incidents, got %d", incidentCount)
	}

	var severity, status, title string
	if err := srv.DB.QueryRow(ctx, `select severity, status, title from alerts`).Scan(&severity, &status, &title); err != nil {
		t.Fatal(err)
	}
	if severity != "P1" || status != "firing" || title != "HighError" {
		t.Fatalf("alert severity=%s status=%s title=%s", severity, status, title)
	}
}

func TestAlertmanagerBearerRouteAcceptsAuthorizationHeader(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "alertmanager", "")

	missing := doJSONAuth(t, srv, "", "", "/api/v1/alertmanager", map[string]any{
		"alerts": []map[string]any{
			{"status": "firing", "labels": map[string]any{"alertname": "HighError", "severity": "critical"}},
		},
	})
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("missing bearer got %d body %s", missing.Code, missing.Body.String())
	}

	res := doJSONAuth(t, srv, "", key, "/api/v1/alertmanager", map[string]any{
		"alerts": []map[string]any{
			{"status": "firing", "labels": map[string]any{"alertname": "HighError", "severity": "critical"}},
		},
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("bearer alertmanager got %d body %s", res.Code, res.Body.String())
	}

	wrongType := doJSONAuth(t, srv, "", key, "/api/v1/webhook", map[string]any{
		"title": "HighError", "severity": "P1", "status": "firing",
	})
	if wrongType.Code != http.StatusUnauthorized {
		t.Fatalf("alertmanager key on webhook route got %d", wrongType.Code)
	}
}

func TestWebhookBearerRouteAcceptsAuthorizationHeader(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "webhook", "")

	res := doJSONAuth(t, srv, "", key, "/api/v1/webhook", map[string]any{
		"title": "HighError", "severity": "P1", "status": "firing",
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("bearer webhook got %d body %s", res.Code, res.Body.String())
	}
}

func TestWebhookPrefersBearerOverPathKey(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "webhook", "")

	res := doJSONAuth(t, srv, "bad-path-key", key, "/api/v1/integrations/bad-path-key/webhook", map[string]any{
		"title": "HighError", "severity": "P1", "status": "firing",
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("bearer ingest got %d body %s", res.Code, res.Body.String())
	}

	wrong := doJSONAuth(t, srv, key, "wrong-bearer", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"title": "HighError", "severity": "P1", "status": "firing",
	})
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer got %d body %s", wrong.Code, wrong.Body.String())
	}
}

func TestWebhookRejectsInvalidFields(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "webhook", "")

	missing := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"severity": "P1", "status": "firing",
	})
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing title got %d", missing.Code)
	}
	badStatus := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"title": "x", "severity": "P1", "status": "pending",
	})
	if badStatus.Code != http.StatusBadRequest {
		t.Fatalf("bad status got %d", badStatus.Code)
	}
}

func TestWebhookDuplicateEventIDIsIdempotent(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "webhook", "")
	payload := map[string]any{
		"title": "HighError", "severity": "P1", "status": "firing", "event_id": "same-event",
	}
	first := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", payload)
	if first.Code != http.StatusOK && first.Code != http.StatusAccepted {
		t.Fatalf("first got %d body %s", first.Code, first.Body.String())
	}
	second := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", payload)
	if second.Code != http.StatusOK {
		t.Fatalf("duplicate got %d body %s", second.Code, second.Body.String())
	}
	var n int
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from alerts`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("duplicate event_id created %d alerts", n)
	}
}

func TestWebhookRoutesServiceByPriority(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	checkout := createServiceNamed(t, srv, adminCookie, "checkout")
	payments := createServiceNamed(t, srv, adminCookie, "payments")
	key := createIntegration(t, srv, adminCookie, "webhook", payments)

	res := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"title": "from-payload", "severity": "P2", "status": "firing",
		"service": "checkout",
		"labels":  map[string]any{"service": "payments"},
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("payload service got %d body %s", res.Code, res.Body.String())
	}
	assertAlertService(t, srv, "from-payload", checkout)

	res = doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"title": "from-label", "severity": "warning", "status": "firing",
		"labels": map[string]any{"service": "checkout"},
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("label service got %d body %s", res.Code, res.Body.String())
	}
	assertAlertService(t, srv, "from-label", checkout)

	res = doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/webhook", map[string]any{
		"title": "from-default", "severity": "info", "status": "firing",
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("default service got %d body %s", res.Code, res.Body.String())
	}
	assertAlertService(t, srv, "from-default", payments)

	keyNoDefault := createIntegration(t, srv, adminCookie, "webhook", "")
	res = doJSON(t, srv, "", "POST", "/api/v1/integrations/"+keyNoDefault+"/webhook", map[string]any{
		"title": "from-unrouted", "severity": "P3", "status": "firing",
		"service": "does-not-exist",
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("unrouted got %d body %s", res.Code, res.Body.String())
	}
	var unroutedID string
	if err := srv.DB.QueryRow(context.Background(), `select id::text from services where name='unrouted'`).Scan(&unroutedID); err != nil {
		t.Fatal(err)
	}
	assertAlertService(t, srv, "from-unrouted", unroutedID)
}

func TestAlertmanagerUsesProvidedFingerprint(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "alertmanager", "")

	res := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/alertmanager", map[string]any{
		"alerts": []map[string]any{
			{
				"status":      "firing",
				"fingerprint": "am-native-fp",
				"labels": map[string]any{
					"alertname": "HighError",
					"severity":  "critical",
					"job":       "api",
				},
			},
		},
	})
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		t.Fatalf("alertmanager got %d body %s", res.Code, res.Body.String())
	}
	var fp string
	if err := srv.DB.QueryRow(context.Background(), `select fingerprint from alerts`).Scan(&fp); err != nil {
		t.Fatal(err)
	}
	if fp != "am-native-fp" {
		t.Fatalf("fingerprint %s", fp)
	}
}

func TestAlertmanagerGeneratesFingerprintWhenMissing(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	key := createIntegration(t, srv, adminCookie, "alertmanager", "")

	post := func(pod string) {
		res := doJSON(t, srv, "", "POST", "/api/v1/integrations/"+key+"/alertmanager", map[string]any{
			"alerts": []map[string]any{
				{
					"status": "firing",
					"labels": map[string]any{
						"alertname": "HighError",
						"severity":  "warning",
						"service":   "unrouted",
						"pod":       pod,
						"job":       "api",
					},
				},
			},
		})
		if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
			t.Fatalf("alertmanager got %d body %s", res.Code, res.Body.String())
		}
	}
	post("a")
	post("b")

	rows, err := srv.DB.Query(context.Background(), `select fingerprint from alerts order by title`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var fps []string
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err != nil {
			t.Fatal(err)
		}
		fps = append(fps, fp)
	}
	if len(fps) != 2 {
		t.Fatalf("alerts=%d", len(fps))
	}
	if fps[0] == "" || fps[1] == "" {
		t.Fatal("generated fingerprint must not be empty")
	}
	if fps[0] == fps[1] {
		t.Fatal("different pods should change generated fingerprint when pod is not ignored")
	}
}

func createIntegration(t *testing.T, srv *testServer, cookie, typ, defaultServiceID string) string {
	t.Helper()
	body := map[string]any{"name": typ + "-int", "type": typ}
	if defaultServiceID != "" {
		body["default_service_id"] = defaultServiceID
	}
	res := doJSON(t, srv, cookie, "POST", "/api/v1/integrations", body)
	if res.Code != http.StatusCreated {
		t.Fatalf("create integration got %d body %s", res.Code, res.Body.String())
	}
	var created struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Key == "" {
		t.Fatal("create integration must return plaintext key")
	}
	return created.Key
}

func createServiceNamed(t *testing.T, srv *testServer, cookie, name string) string {
	t.Helper()
	res := doJSON(t, srv, cookie, "POST", "/api/v1/services", map[string]any{
		"name":                 name,
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create service %s got %d body %s", name, res.Code, res.Body.String())
	}
	var svc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &svc); err != nil {
		t.Fatal(err)
	}
	return svc.ID
}

func assertAlertService(t *testing.T, srv *testServer, title, serviceID string) {
	t.Helper()
	var got string
	if err := srv.DB.QueryRow(context.Background(), `select service_id::text from alerts where title=$1`, title).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != serviceID {
		t.Fatalf("alert %s service_id=%s want %s", title, got, serviceID)
	}
}

func doJSONAuth(t *testing.T, srv *testServer, pathKey, bearer, path string, body any) jsonResult {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	_ = pathKey
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	return jsonResult{Code: rec.Code, Header: rec.Header(), Body: rec.Body}
}

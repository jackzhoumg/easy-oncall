package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestMemberCannotCreateSilence(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, memberCookie, "POST", "/api/v1/silences", map[string]any{
		"matchers":  map[string]string{"alertname": "HighError"},
		"starts_at": time.Now().UTC().Format(time.RFC3339),
		"ends_at":   time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"comment":   "mute",
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestAdminSilenceCRUD(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")

	svcRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "checkout",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if svcRes.Code != http.StatusCreated {
		t.Fatalf("create service got %d body %s", svcRes.Code, svcRes.Body.String())
	}
	var svc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(svcRes.Body.Bytes(), &svc); err != nil {
		t.Fatal(err)
	}

	start := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	end := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/silences", map[string]any{
		"service_id": svc.ID,
		"matchers":   map[string]string{"alertname": "HighError"},
		"starts_at":  start,
		"ends_at":    end,
		"comment":    "deploy",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var body struct {
		ID        string            `json:"id"`
		ServiceID string            `json:"service_id"`
		Matchers  map[string]string `json:"matchers"`
		Comment   string            `json:"comment"`
		CreatedBy string            `json:"created_by"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ID == "" || body.ServiceID != svc.ID || body.Matchers["alertname"] != "HighError" || body.Comment != "deploy" || body.CreatedBy == "" {
		t.Fatalf("unexpected create body %+v", body)
	}

	listed := doJSON(t, srv, memberCookie, "GET", "/api/v1/silences", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("member list got %d body %s", listed.Code, listed.Body.String())
	}

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/silences/"+body.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/silences/"+body.ID, map[string]any{
		"service_id": svc.ID,
		"matchers":   map[string]string{"alertname": "HighError"},
		"starts_at":  start,
		"ends_at":    end,
		"comment":    "deploy-2",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update got %d body %s", updated.Code, updated.Body.String())
	}

	memberPut := doJSON(t, srv, memberCookie, "PUT", "/api/v1/silences/"+body.ID, map[string]any{
		"comment": "nope",
	})
	if memberPut.Code != http.StatusForbidden {
		t.Fatalf("member PUT got %d", memberPut.Code)
	}
	memberDel := doJSON(t, srv, memberCookie, "DELETE", "/api/v1/silences/"+body.ID, nil)
	if memberDel.Code != http.StatusForbidden {
		t.Fatalf("member DELETE got %d", memberDel.Code)
	}

	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/silences/"+body.ID, nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete got %d body %s", del.Code, del.Body.String())
	}
}

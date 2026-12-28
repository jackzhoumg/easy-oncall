package httpapi

import (
	"context"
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

func TestSilenceListPaginatesAndOrdersByUpdatedAtDesc(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()

	start := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	end := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	create := func(comment string) string {
		t.Helper()
		res := doJSON(t, srv, adminCookie, "POST", "/api/v1/silences", map[string]any{
			"matchers":  map[string]string{"alertname": comment},
			"starts_at": start,
			"ends_at":   end,
			"comment":   comment,
		})
		if res.Code != http.StatusCreated {
			t.Fatalf("create %s got %d body %s", comment, res.Code, res.Body.String())
		}
		var body struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.ID
	}

	olderID := create("older")
	newerID := create("newer")
	if _, err := srv.DB.Exec(ctx, `update silences set updated_at = now() - interval '2 minutes' where id = $1`, olderID); err != nil {
		t.Fatalf("silences.updated_at missing: %v", err)
	}
	if _, err := srv.DB.Exec(ctx, `update silences set updated_at = now() - interval '1 minute' where id = $1`, newerID); err != nil {
		t.Fatal(err)
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/silences/"+olderID, map[string]any{
		"comment": "older-updated",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update older silence got %d body %s", updated.Code, updated.Body.String())
	}

	page1 := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/silences?page=1&page_size=1", nil))
	if page1.Page != 1 || page1.PageSize != 1 || page1.Total < 2 || len(page1.Items) != 1 {
		t.Fatalf("silences page1 = %+v", page1)
	}
	if page1.Items[0]["id"] != olderID {
		t.Fatalf("silences not ordered by updated_at desc: first=%v want %s", page1.Items[0]["id"], olderID)
	}
	page2 := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/silences?page=2&page_size=1", nil))
	if page2.Page != 2 || page2.PageSize != 1 || len(page2.Items) != 1 {
		t.Fatalf("silences page2 = %+v", page2)
	}
	if page2.Items[0]["id"] != newerID {
		t.Fatalf("silences page2 id=%v want %s", page2.Items[0]["id"], newerID)
	}
}

func TestSilenceCreateAndUpdateEnqueueLiftSilenceJob(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()

	start := time.Now().UTC().Add(-time.Minute)
	end := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/silences", map[string]any{
		"matchers":  map[string]string{"alertname": "HighError"},
		"starts_at": start.Format(time.RFC3339),
		"ends_at":   end.Format(time.RFC3339),
		"comment":   "mute",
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

	var kind, uniqueKey string
	var runAt time.Time
	if err := srv.DB.QueryRow(ctx, `
		select kind, unique_key, run_at from jobs where unique_key = $1`,
		"lift_silence:"+body.ID).Scan(&kind, &uniqueKey, &runAt); err != nil {
		t.Fatalf("expected lift_silence job after create: %v", err)
	}
	if kind != "lift_silence" {
		t.Fatalf("kind = %s, want lift_silence", kind)
	}
	if uniqueKey != "lift_silence:"+body.ID {
		t.Fatalf("unique_key = %s, want lift_silence:%s", uniqueKey, body.ID)
	}
	if !runAt.UTC().Equal(end) && runAt.UTC().Sub(end).Abs() > time.Second {
		t.Fatalf("run_at = %s, want %s", runAt.UTC(), end)
	}

	newEnd := end.Add(2 * time.Hour)
	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/silences/"+body.ID, map[string]any{
		"ends_at": newEnd.Format(time.RFC3339),
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update got %d body %s", updated.Code, updated.Body.String())
	}

	var jobCount int
	if err := srv.DB.QueryRow(ctx, `select count(*) from jobs where kind = 'lift_silence'`).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 1 {
		t.Fatalf("lift_silence jobs = %d, want 1 after update", jobCount)
	}
	if err := srv.DB.QueryRow(ctx, `
		select run_at from jobs where unique_key = $1`,
		"lift_silence:"+body.ID).Scan(&runAt); err != nil {
		t.Fatal(err)
	}
	if !runAt.UTC().Equal(newEnd) && runAt.UTC().Sub(newEnd).Abs() > time.Second {
		t.Fatalf("updated run_at = %s, want %s", runAt.UTC(), newEnd)
	}
}

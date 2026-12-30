package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestMemberCannotCreateSchedule(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	adminID := lookupUserID(t, srv, "admin")
	res := doJSON(t, srv, memberCookie, "POST", "/api/v1/schedules", map[string]any{
		"name":         "primary",
		"rotation":     "weekly",
		"participants": []string{adminID},
		"starts_at":    "2026-12-28T00:00:00+08:00",
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestAdminScheduleCRUDOnCallAndOverrides(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules", map[string]any{
		"name":         "primary",
		"rotation":     "weekly",
		"participants": []string{adminID, memberID},
		"starts_at":    "2026-12-28T00:00:00+08:00",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var sched struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Rotation     string   `json:"rotation"`
		Participants []string `json:"participants"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &sched); err != nil {
		t.Fatal(err)
	}
	if sched.ID == "" || sched.Name != "primary" || sched.Rotation != "weekly" || len(sched.Participants) != 2 {
		t.Fatalf("unexpected schedule %+v", sched)
	}

	listed := decodePaginatedList(t, doJSON(t, srv, memberCookie, "GET", "/api/v1/schedules", nil))
	if listed.Page != 1 || listed.PageSize != 20 || listed.Total < 1 {
		t.Fatalf("list %+v", listed)
	}

	got := doJSON(t, srv, memberCookie, "GET", "/api/v1/schedules/"+sched.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}

	oncall := doJSON(t, srv, memberCookie, "GET", "/api/v1/schedules/"+sched.ID+"/oncall?at=2027-01-05T01:00:00%2B08:00", nil)
	if oncall.Code != http.StatusOK {
		t.Fatalf("oncall got %d body %s", oncall.Code, oncall.Body.String())
	}
	var oncallBody struct {
		UserID     string `json:"user_id"`
		NextUserID string `json:"next_user_id"`
		HandoffAt  string `json:"handoff_at"`
		Override   bool   `json:"override"`
	}
	if err := json.Unmarshal(oncall.Body.Bytes(), &oncallBody); err != nil {
		t.Fatal(err)
	}
	if oncallBody.UserID != memberID {
		t.Fatalf("oncall user_id = %s, want member %s", oncallBody.UserID, memberID)
	}
	if oncallBody.Override {
		t.Fatal("rotation oncall should not be marked override")
	}
	if oncallBody.NextUserID != adminID {
		t.Fatalf("next_user_id = %s, want admin %s", oncallBody.NextUserID, adminID)
	}
	if oncallBody.HandoffAt == "" {
		t.Fatal("handoff_at missing")
	}

	ov := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules/"+sched.ID+"/overrides", map[string]any{
		"user_id":   adminID,
		"starts_at": "2027-01-05T00:00:00+08:00",
		"ends_at":   "2027-01-06T00:00:00+08:00",
	})
	if ov.Code != http.StatusCreated {
		t.Fatalf("create override got %d body %s", ov.Code, ov.Body.String())
	}
	var override struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(ov.Body.Bytes(), &override); err != nil {
		t.Fatal(err)
	}

	oncall = doJSON(t, srv, memberCookie, "GET", "/api/v1/schedules/"+sched.ID+"/oncall?at=2027-01-05T01:00:00%2B08:00", nil)
	if oncall.Code != http.StatusOK {
		t.Fatalf("overridden oncall got %d body %s", oncall.Code, oncall.Body.String())
	}
	if err := json.Unmarshal(oncall.Body.Bytes(), &oncallBody); err != nil {
		t.Fatal(err)
	}
	if oncallBody.UserID != adminID {
		t.Fatalf("overridden oncall user_id = %s, want admin %s", oncallBody.UserID, adminID)
	}
	if !oncallBody.Override {
		t.Fatal("overridden oncall should be marked override")
	}
	if oncallBody.NextUserID != memberID {
		t.Fatalf("after override next_user_id = %s, want member %s", oncallBody.NextUserID, memberID)
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/schedules/"+sched.ID, map[string]any{
		"name":         "primary-updated",
		"rotation":     "daily",
		"participants": []string{adminID, memberID},
		"starts_at":    "2026-12-28T00:00:00+08:00",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update got %d body %s", updated.Code, updated.Body.String())
	}

	memberWrite := doJSON(t, srv, memberCookie, "PUT", "/api/v1/schedules/"+sched.ID, map[string]any{
		"name": "nope",
	})
	if memberWrite.Code != http.StatusForbidden {
		t.Fatalf("member PUT got %d", memberWrite.Code)
	}

	deleted := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/schedules/"+sched.ID, nil)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete got %d body %s", deleted.Code, deleted.Body.String())
	}
}

func TestHistoricalOverrideIsReadOnly(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules", map[string]any{
		"name":         "hist",
		"rotation":     "weekly",
		"participants": []string{adminID, memberID},
		"starts_at":    "2026-01-01T00:00:00+08:00",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var sched struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &sched); err != nil {
		t.Fatal(err)
	}

	pastEnd := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	pastStart := time.Now().Add(-4 * time.Hour).UTC().Format(time.RFC3339)
	ov := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules/"+sched.ID+"/overrides", map[string]any{
		"user_id":   memberID,
		"starts_at": pastStart,
		"ends_at":   pastEnd,
	})
	if ov.Code != http.StatusCreated {
		t.Fatalf("create historical override got %d body %s", ov.Code, ov.Body.String())
	}
	var override struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(ov.Body.Bytes(), &override); err != nil {
		t.Fatal(err)
	}

	put := doJSON(t, srv, adminCookie, "PUT", "/api/v1/schedules/"+sched.ID+"/overrides/"+override.ID, map[string]any{
		"user_id":   adminID,
		"starts_at": pastStart,
		"ends_at":   pastEnd,
	})
	if put.Code != http.StatusConflict && put.Code != http.StatusBadRequest {
		t.Fatalf("update historical override got %d body %s", put.Code, put.Body.String())
	}
	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/schedules/"+sched.ID+"/overrides/"+override.ID, nil)
	if del.Code != http.StatusConflict && del.Code != http.StatusBadRequest {
		t.Fatalf("delete historical override got %d body %s", del.Code, del.Body.String())
	}

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/schedules/"+sched.ID+"/overrides/"+override.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("historical override must remain readable, got %d body %s", got.Code, got.Body.String())
	}
}

func TestEscalationScheduleTargetMustExist(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	missing := "00000000-0000-0000-0000-000000000099"
	res := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "needs-schedule",
		"steps": []map[string]any{{
			"step_order":   1,
			"wait_seconds": 300,
			"target_type":  "schedule",
			"target_id":    missing,
		}},
	})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("missing schedule target got %d body %s", res.Code, res.Body.String())
	}

	adminID := lookupUserID(t, srv, "admin")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules", map[string]any{
		"name":         "esc-target",
		"rotation":     "weekly",
		"participants": []string{adminID},
		"starts_at":    "2026-12-28T00:00:00+08:00",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create schedule got %d body %s", created.Code, created.Body.String())
	}
	var sched struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &sched); err != nil {
		t.Fatal(err)
	}

	ok := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "with-schedule",
		"steps": []map[string]any{{
			"step_order":   1,
			"wait_seconds": 300,
			"target_type":  "schedule",
			"target_id":    sched.ID,
		}},
	})
	if ok.Code != http.StatusCreated {
		t.Fatalf("existing schedule target got %d body %s", ok.Code, ok.Body.String())
	}

	upd := doJSON(t, srv, adminCookie, "PUT", "/api/v1/escalation-policies/"+policyIDFromCreate(t, ok), map[string]any{
		"steps": []map[string]any{{
			"step_order":   1,
			"wait_seconds": 300,
			"target_type":  "schedule",
			"target_id":    missing,
		}},
	})
	if upd.Code != http.StatusBadRequest {
		t.Fatalf("update missing schedule target got %d body %s", upd.Code, upd.Body.String())
	}
}

func policyIDFromCreate(t *testing.T, res jsonResult) string {
	t.Helper()
	var body struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ID == "" {
		t.Fatalf("missing policy id in %s", res.Body.String())
	}
	return body.ID
}

func TestDeleteScheduleConflictWhenEscalationTargetRemains(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules", map[string]any{
		"name":         "referenced",
		"rotation":     "weekly",
		"participants": []string{adminID},
		"starts_at":    "2026-12-28T00:00:00+08:00",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create schedule got %d body %s", created.Code, created.Body.String())
	}
	var sched struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &sched); err != nil {
		t.Fatal(err)
	}
	policy := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "refs-schedule",
		"steps": []map[string]any{{
			"step_order":   1,
			"wait_seconds": 300,
			"target_type":  "schedule",
			"target_id":    sched.ID,
		}},
	})
	if policy.Code != http.StatusCreated {
		t.Fatalf("create policy got %d body %s", policy.Code, policy.Body.String())
	}
	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/schedules/"+sched.ID, nil)
	if del.Code != http.StatusConflict {
		t.Fatalf("delete referenced schedule got %d body %s", del.Code, del.Body.String())
	}
}

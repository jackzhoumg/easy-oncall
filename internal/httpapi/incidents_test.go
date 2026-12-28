package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestUnauthenticatedCannotListIncidents(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", "GET", "/api/v1/incidents", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestMemberCanCreateAndAckIncident(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")
	svcID := createTestService(t, srv, adminCookie, "checkout")

	created := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents", map[string]any{
		"service_id": svcID,
		"title":      "manual checkout outage",
		"severity":   "P1",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var inc incidentBody
	if err := json.Unmarshal(created.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.ID == "" || inc.Status != "Triggered" || inc.Title != "manual checkout outage" || inc.Severity != "P1" || inc.Version != 1 {
		t.Fatalf("unexpected create body %+v", inc)
	}

	acked := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{
		"version": inc.Version,
	})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}
	if err := json.Unmarshal(acked.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Acknowledged" || inc.Version != 2 || inc.AssigneeID == "" {
		t.Fatalf("unexpected ack body %+v", inc)
	}

	assertIncidentEvent(t, srv, inc.ID, "ack", "ui")
}

func TestAdminCanResolveIncident(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "payments")
	inc := createManualIncident(t, srv, adminCookie, svcID, "manual payments", "P2")

	resolved := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{
		"version": inc.Version,
	})
	if resolved.Code != http.StatusOK {
		t.Fatalf("resolve got %d body %s", resolved.Code, resolved.Body.String())
	}
	if err := json.Unmarshal(resolved.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Resolved" {
		t.Fatalf("status = %s, want Resolved", inc.Status)
	}
	assertIncidentEvent(t, srv, inc.ID, "resolve", "ui")
}

func TestIncidentOptimisticLockConflict(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "search")
	inc := createManualIncident(t, srv, adminCookie, svcID, "manual search", "P3")

	first := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{
		"version": inc.Version,
	})
	if first.Code != http.StatusOK {
		t.Fatalf("first ack got %d body %s", first.Code, first.Body.String())
	}

	stale := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{
		"version": inc.Version,
	})
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale version got %d body %s, want 409", stale.Code, stale.Body.String())
	}
}

func TestIncidentIllegalResolveFromSuppressed(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "billing")
	inc := createManualIncident(t, srv, adminCookie, svcID, "manual billing", "P2")
	if _, err := srv.DB.Exec(context.Background(), `update incidents set status = 'Suppressed' where id = $1`, inc.ID); err != nil {
		t.Fatal(err)
	}

	res := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{
		"version": inc.Version,
	})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("got %d body %s, want 400", res.Code, res.Body.String())
	}
}

func TestIncidentUnackSnoozeReassignAndComment(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")
	svcID := createTestService(t, srv, adminCookie, "cart")
	inc := createManualIncident(t, srv, memberCookie, svcID, "manual cart", "P1")

	acked := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{"version": inc.Version})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}
	if err := json.Unmarshal(acked.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}

	badSnooze := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/snooze", map[string]any{
		"version":          inc.Version,
		"duration_minutes": 45,
	})
	if badSnooze.Code != http.StatusBadRequest {
		t.Fatalf("invalid snooze got %d body %s, want 400", badSnooze.Code, badSnooze.Body.String())
	}

	snoozed := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/snooze", map[string]any{
		"version":          inc.Version,
		"duration_minutes": 15,
	})
	if snoozed.Code != http.StatusOK {
		t.Fatalf("snooze got %d body %s", snoozed.Code, snoozed.Body.String())
	}
	if err := json.Unmarshal(snoozed.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Snoozed" {
		t.Fatalf("status = %s, want Snoozed", inc.Status)
	}
	assertIncidentEvent(t, srv, inc.ID, "snooze", "ui")

	var memberID string
	if err := srv.DB.QueryRow(context.Background(), `select id from users where username = 'member'`).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	reassigned := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/reassign", map[string]any{
		"version":     inc.Version,
		"assignee_id": memberID,
	})
	if reassigned.Code != http.StatusOK {
		t.Fatalf("reassign got %d body %s", reassigned.Code, reassigned.Body.String())
	}
	if err := json.Unmarshal(reassigned.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Snoozed" || inc.AssigneeID != memberID {
		t.Fatalf("unexpected reassign body %+v", inc)
	}
	assertIncidentEvent(t, srv, inc.ID, "reassign", "ui")

	commented := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/comments", map[string]any{
		"body": "looking at redis",
	})
	if commented.Code != http.StatusCreated && commented.Code != http.StatusOK {
		t.Fatalf("comment got %d body %s", commented.Code, commented.Body.String())
	}
	assertIncidentEvent(t, srv, inc.ID, "comment", "ui")

	if _, err := srv.DB.Exec(context.Background(), `update incidents set status = 'Acknowledged', snoozed_until = null where id = $1`, inc.ID); err != nil {
		t.Fatal(err)
	}
	got := doJSON(t, srv, memberCookie, "GET", "/api/v1/incidents/"+inc.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}
	if err := json.Unmarshal(got.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	unacked := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/unack", map[string]any{"version": inc.Version})
	if unacked.Code != http.StatusOK {
		t.Fatalf("unack got %d body %s", unacked.Code, unacked.Body.String())
	}
	if err := json.Unmarshal(unacked.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Triggered" {
		t.Fatalf("status = %s, want Triggered", inc.Status)
	}
	assertIncidentEvent(t, srv, inc.ID, "unack", "ui")
}

func TestIncidentListPaginatesFiltersAndOrdersByUpdatedAtDesc(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")
	svcA := createTestService(t, srv, adminCookie, "svc-a")
	svcB := createTestService(t, srv, adminCookie, "svc-b")

	a1 := createManualIncident(t, srv, adminCookie, svcA, "a1", "P1")
	time.Sleep(20 * time.Millisecond)
	a2 := createManualIncident(t, srv, adminCookie, svcA, "a2", "P2")
	time.Sleep(20 * time.Millisecond)
	b1 := createManualIncident(t, srv, adminCookie, svcB, "b1", "P1")

	acked := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+a1.ID+"/ack", map[string]any{"version": a1.Version})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}

	listed := doJSON(t, srv, memberCookie, "GET", "/api/v1/incidents?page=1&page_size=2", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list got %d body %s", listed.Code, listed.Body.String())
	}
	var page struct {
		Items    []incidentBody `json:"items"`
		Page     int            `json:"page"`
		PageSize int            `json:"page_size"`
		Total    int64          `json:"total"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || page.Page != 1 || page.PageSize != 2 || len(page.Items) != 2 {
		t.Fatalf("unexpected page %+v", page)
	}
	if page.Items[0].ID != a1.ID {
		t.Fatalf("default order first = %s, want recently updated %s", page.Items[0].ID, a1.ID)
	}

	filtered := doJSON(t, srv, memberCookie, "GET", "/api/v1/incidents?service_id="+svcA+"&severity=P2&status=Triggered", nil)
	if filtered.Code != http.StatusOK {
		t.Fatalf("filter got %d body %s", filtered.Code, filtered.Body.String())
	}
	if err := json.Unmarshal(filtered.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != a2.ID {
		t.Fatalf("unexpected filter %+v items=%+v", page, page.Items)
	}

	_ = b1
}

func TestGetIncidentIncludesTimeline(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "timeline")
	inc := createManualIncident(t, srv, adminCookie, svcID, "manual timeline", "P3")

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/incidents/"+inc.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}
	var detail struct {
		incidentBody
		Events []struct {
			Action  string `json:"action"`
			Source  string `json:"source"`
			ActorID string `json:"actor_id"`
		} `json:"events"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ID != inc.ID {
		t.Fatalf("id = %s, want %s", detail.ID, inc.ID)
	}
	if len(detail.Events) == 0 {
		t.Fatal("expected timeline events")
	}
	found := false
	for _, ev := range detail.Events {
		if ev.Action == "create" && ev.Source == "ui" && ev.ActorID != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing create event: %+v", detail.Events)
	}
}

func TestAckCancelsPendingIncidentJobs(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "jobs")
	inc := createManualIncident(t, srv, adminCookie, svcID, "manual jobs", "P1")

	if _, err := srv.DB.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values ('escalate', jsonb_build_object('incident_id', $1::text), now() + interval '5 minutes', $2)
	`, inc.ID, "escalate:"+inc.ID); err != nil {
		t.Fatal(err)
	}

	acked := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{"version": inc.Version})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}

	var escalateJobs, timeoutJobs int
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from jobs where payload->>'incident_id' = $1 and kind = 'escalate'`, inc.ID).Scan(&escalateJobs); err != nil {
		t.Fatal(err)
	}
	if escalateJobs != 0 {
		t.Fatalf("pending escalate jobs = %d, want 0 after ack", escalateJobs)
	}
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from jobs where payload->>'incident_id' = $1 and kind = 'ack_timeout'`, inc.ID).Scan(&timeoutJobs); err != nil {
		t.Fatal(err)
	}
	if timeoutJobs != 1 {
		t.Fatalf("ack_timeout jobs = %d, want 1 after ack", timeoutJobs)
	}
}

func TestResolveCancelsPendingIncidentJobs(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "jobs-resolve")
	inc := createManualIncident(t, srv, adminCookie, svcID, "manual jobs resolve", "P1")

	if _, err := srv.DB.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values
		  ('escalate', jsonb_build_object('incident_id', $1::text), now() + interval '5 minutes', $2),
		  ('snooze', jsonb_build_object('incident_id', $1::text), now() + interval '15 minutes', $3)
	`, inc.ID, "escalate:"+inc.ID, "snooze:"+inc.ID); err != nil {
		t.Fatal(err)
	}

	resolved := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{"version": inc.Version})
	if resolved.Code != http.StatusOK {
		t.Fatalf("resolve got %d body %s", resolved.Code, resolved.Body.String())
	}

	var n int
	if err := srv.DB.QueryRow(context.Background(), `
		select count(*) from jobs
		where payload->>'incident_id' = $1
		  and kind in ('escalate', 'snooze', 'ack_timeout', 'ack_escalate')
	`, inc.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("pending escalate/snooze/ack jobs = %d, want 0 after resolve", n)
	}
}

func TestAckUnackSnoozeResolveKeepPendingNotifyJobs(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	assertKeepsNotify := func(t *testing.T, incID, action, escalateKey string) {
		t.Helper()
		var notifyJobs, cancelledEscalate int
		if err := srv.DB.QueryRow(context.Background(), `select count(*) from jobs where payload->>'incident_id' = $1 and kind = 'notify'`, incID).Scan(&notifyJobs); err != nil {
			t.Fatal(err)
		}
		if notifyJobs == 0 {
			t.Fatalf("%s deleted pending notify jobs", action)
		}
		if err := srv.DB.QueryRow(context.Background(), `select count(*) from jobs where unique_key = $1`, escalateKey).Scan(&cancelledEscalate); err != nil {
			t.Fatal(err)
		}
		if cancelledEscalate != 0 {
			t.Fatalf("%s left inserted escalate job %s", action, escalateKey)
		}
	}

	insertNotifyAndEscalate := func(t *testing.T, incID, suffix string) {
		t.Helper()
		if _, err := srv.DB.Exec(context.Background(), `
			insert into jobs (kind, payload, run_at, unique_key)
			values
			  ('notify', jsonb_build_object('incident_id', $1::text, 'user_id', 'u1'), now() + interval '1 minute', $2),
			  ('escalate', jsonb_build_object('incident_id', $1::text), now() + interval '5 minutes', $3)
		`, incID, "notify:"+incID+":"+suffix, "escalate:"+incID+":"+suffix); err != nil {
			t.Fatal(err)
		}
	}

	svcAck := createTestService(t, srv, adminCookie, "keep-notify-ack")
	incAck := createManualIncident(t, srv, adminCookie, svcAck, "keep notify ack", "P1")
	insertNotifyAndEscalate(t, incAck.ID, "ack")
	acked := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+incAck.ID+"/ack", map[string]any{"version": incAck.Version})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}
	assertKeepsNotify(t, incAck.ID, "ack", "escalate:"+incAck.ID+":ack")

	svcUnack := createTestService(t, srv, adminCookie, "keep-notify-unack")
	incUnack := createManualIncident(t, srv, adminCookie, svcUnack, "keep notify unack", "P1")
	ackedUnack := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+incUnack.ID+"/ack", map[string]any{"version": incUnack.Version})
	if ackedUnack.Code != http.StatusOK {
		t.Fatalf("ack before unack got %d body %s", ackedUnack.Code, ackedUnack.Body.String())
	}
	if err := json.Unmarshal(ackedUnack.Body.Bytes(), &incUnack); err != nil {
		t.Fatal(err)
	}
	insertNotifyAndEscalate(t, incUnack.ID, "unack")
	unacked := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+incUnack.ID+"/unack", map[string]any{"version": incUnack.Version})
	if unacked.Code != http.StatusOK {
		t.Fatalf("unack got %d body %s", unacked.Code, unacked.Body.String())
	}
	assertKeepsNotify(t, incUnack.ID, "unack", "escalate:"+incUnack.ID+":unack")

	svcSnooze := createTestService(t, srv, adminCookie, "keep-notify-snooze")
	incSnooze := createManualIncident(t, srv, adminCookie, svcSnooze, "keep notify snooze", "P1")
	ackedSnooze := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+incSnooze.ID+"/ack", map[string]any{"version": incSnooze.Version})
	if ackedSnooze.Code != http.StatusOK {
		t.Fatalf("ack before snooze got %d body %s", ackedSnooze.Code, ackedSnooze.Body.String())
	}
	if err := json.Unmarshal(ackedSnooze.Body.Bytes(), &incSnooze); err != nil {
		t.Fatal(err)
	}
	insertNotifyAndEscalate(t, incSnooze.ID, "snooze")
	snoozed := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+incSnooze.ID+"/snooze", map[string]any{
		"version":          incSnooze.Version,
		"duration_minutes": 15,
	})
	if snoozed.Code != http.StatusOK {
		t.Fatalf("snooze got %d body %s", snoozed.Code, snoozed.Body.String())
	}
	assertKeepsNotify(t, incSnooze.ID, "snooze", "escalate:"+incSnooze.ID+":snooze")

	svcResolve := createTestService(t, srv, adminCookie, "keep-notify-resolve")
	incResolve := createManualIncident(t, srv, adminCookie, svcResolve, "keep notify resolve", "P1")
	insertNotifyAndEscalate(t, incResolve.ID, "resolve")
	resolved := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+incResolve.ID+"/resolve", map[string]any{"version": incResolve.Version})
	if resolved.Code != http.StatusOK {
		t.Fatalf("resolve got %d body %s", resolved.Code, resolved.Body.String())
	}
	assertKeepsNotify(t, incResolve.ID, "resolve", "escalate:"+incResolve.ID+":resolve")
}

func TestAckResolveSnoozeAreIdempotentIncludingStaleVersion(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")
	svcID := createTestService(t, srv, adminCookie, "idempotent")

	inc := createManualIncident(t, srv, adminCookie, svcID, "idempotent ack", "P1")
	acked := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{"version": inc.Version})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}
	if err := json.Unmarshal(acked.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	ackVersion := inc.Version
	ackAssignee := inc.AssigneeID

	repeatAck := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{"version": inc.Version})
	if repeatAck.Code != http.StatusOK {
		t.Fatalf("repeat ack got %d body %s, want 200", repeatAck.Code, repeatAck.Body.String())
	}
	if err := json.Unmarshal(repeatAck.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Acknowledged" || inc.Version != ackVersion || inc.AssigneeID != ackAssignee {
		t.Fatalf("repeat ack mutated incident %+v", inc)
	}

	staleAck := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{"version": 1})
	if staleAck.Code != http.StatusOK {
		t.Fatalf("stale ack retry got %d body %s, want 200", staleAck.Code, staleAck.Body.String())
	}
	if err := json.Unmarshal(staleAck.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Acknowledged" || inc.Version != ackVersion {
		t.Fatalf("stale ack retry body %+v", inc)
	}

	snoozed := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/snooze", map[string]any{
		"version":          inc.Version,
		"duration_minutes": 15,
	})
	if snoozed.Code != http.StatusOK {
		t.Fatalf("snooze got %d body %s", snoozed.Code, snoozed.Body.String())
	}
	if err := json.Unmarshal(snoozed.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	snoozeVersion := inc.Version

	repeatSnooze := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/snooze", map[string]any{
		"version":          inc.Version,
		"duration_minutes": 30,
	})
	if repeatSnooze.Code != http.StatusOK {
		t.Fatalf("repeat snooze got %d body %s, want 200", repeatSnooze.Code, repeatSnooze.Body.String())
	}
	if err := json.Unmarshal(repeatSnooze.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Snoozed" || inc.Version != snoozeVersion {
		t.Fatalf("repeat snooze mutated incident %+v", inc)
	}

	staleSnooze := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/snooze", map[string]any{
		"version":          ackVersion,
		"duration_minutes": 15,
	})
	if staleSnooze.Code != http.StatusOK {
		t.Fatalf("stale snooze retry got %d body %s, want 200", staleSnooze.Code, staleSnooze.Body.String())
	}

	resolved := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{"version": inc.Version})
	if resolved.Code != http.StatusOK {
		t.Fatalf("resolve got %d body %s", resolved.Code, resolved.Body.String())
	}
	if err := json.Unmarshal(resolved.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	resolveVersion := inc.Version

	repeatResolve := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{"version": inc.Version})
	if repeatResolve.Code != http.StatusOK {
		t.Fatalf("repeat resolve got %d body %s, want 200", repeatResolve.Code, repeatResolve.Body.String())
	}
	if err := json.Unmarshal(repeatResolve.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Resolved" || inc.Version != resolveVersion {
		t.Fatalf("repeat resolve mutated incident %+v", inc)
	}

	staleResolve := doJSON(t, srv, memberCookie, "POST", "/api/v1/incidents/"+inc.ID+"/resolve", map[string]any{"version": snoozeVersion})
	if staleResolve.Code != http.StatusOK {
		t.Fatalf("stale resolve retry got %d body %s, want 200", staleResolve.Code, staleResolve.Body.String())
	}
}

func TestReassignOnTriggeredPersistsAssignee(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "reassign-triggered")
	inc := createManualIncident(t, srv, adminCookie, svcID, "triggered reassign", "P2")

	var memberID string
	if err := srv.DB.QueryRow(context.Background(), `select id from users where username = 'member'`).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	reassigned := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/reassign", map[string]any{
		"version":     inc.Version,
		"assignee_id": memberID,
	})
	if reassigned.Code != http.StatusOK {
		t.Fatalf("reassign got %d body %s", reassigned.Code, reassigned.Body.String())
	}
	if err := json.Unmarshal(reassigned.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Triggered" || inc.AssigneeID != memberID {
		t.Fatalf("reassign response %+v, want Triggered assignee %s", inc, memberID)
	}

	var storedAssignee *string
	if err := srv.DB.QueryRow(context.Background(), `select assignee_id::text from incidents where id = $1`, inc.ID).Scan(&storedAssignee); err != nil {
		t.Fatal(err)
	}
	if storedAssignee == nil || *storedAssignee != memberID {
		t.Fatalf("stored assignee = %v, want %s", storedAssignee, memberID)
	}
}

func TestReassignDoesNotCancelIncidentJobs(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "reassign-jobs")
	inc := createManualIncident(t, srv, adminCookie, svcID, "reassign keeps jobs", "P1")

	if _, err := srv.DB.Exec(context.Background(), `
		insert into jobs (kind, payload, run_at, unique_key)
		values
		  ('escalate', jsonb_build_object('incident_id', $1::text), now() + interval '5 minutes', $2),
		  ('snooze', jsonb_build_object('incident_id', $1::text), now() + interval '15 minutes', $3)
	`, inc.ID, "escalate:"+inc.ID, "snooze:"+inc.ID); err != nil {
		t.Fatal(err)
	}

	var memberID string
	if err := srv.DB.QueryRow(context.Background(), `select id from users where username = 'member'`).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	reassigned := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/reassign", map[string]any{
		"version":     inc.Version,
		"assignee_id": memberID,
	})
	if reassigned.Code != http.StatusOK {
		t.Fatalf("reassign got %d body %s", reassigned.Code, reassigned.Body.String())
	}

	var n int
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from jobs where payload->>'incident_id' = $1`, inc.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 2 {
		t.Fatalf("pending jobs = %d, want at least the 2 inserted jobs after reassign", n)
	}
	var kept int
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from jobs where unique_key in ($1, $2)`, "escalate:"+inc.ID, "snooze:"+inc.ID).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 2 {
		t.Fatalf("kept inserted jobs = %d, want 2 after reassign", kept)
	}
}

func TestManualCreateIdempotencyKeyReturnsSameIncident(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "manual-idem")
	body := map[string]any{
		"service_id":      svcID,
		"title":           "retry after start",
		"severity":        "P2",
		"idempotency_key": "create-retry-1",
	}
	first := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents", body)
	if first.Code != http.StatusCreated {
		t.Fatalf("first create got %d body %s", first.Code, first.Body.String())
	}
	var created incidentBody
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents", body)
	if second.Code != http.StatusOK && second.Code != http.StatusCreated {
		t.Fatalf("retry create got %d body %s", second.Code, second.Body.String())
	}
	var retried incidentBody
	if err := json.Unmarshal(second.Body.Bytes(), &retried); err != nil {
		t.Fatal(err)
	}
	if retried.ID != created.ID {
		t.Fatalf("retry created %s, want original %s", retried.ID, created.ID)
	}
	var n int
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from incidents where fingerprint = $1`, "manual-idem-create-retry-1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("incidents with idempotency fingerprint = %d, want 1", n)
	}
}

func TestManualIncidentStaysOpenWithoutHumanResolve(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "manual-open")
	inc := createManualIncident(t, srv, adminCookie, svcID, "needs human close", "P2")

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/incidents/"+inc.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}
	if err := json.Unmarshal(got.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	if inc.Status != "Triggered" {
		t.Fatalf("manual incident status = %s, want Triggered until a human resolves it", inc.Status)
	}
}

type incidentBody struct {
	ID         string `json:"id"`
	ServiceID  string `json:"service_id"`
	Title      string `json:"title"`
	Severity   string `json:"severity"`
	Status     string `json:"status"`
	AssigneeID string `json:"assignee_id"`
	Version    int    `json:"version"`
}

func createTestService(t *testing.T, srv *testServer, cookie, name string) string {
	t.Helper()
	res := doJSON(t, srv, cookie, "POST", "/api/v1/services", map[string]any{
		"name":                 name,
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create service got %d body %s", res.Code, res.Body.String())
	}
	var svc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &svc); err != nil {
		t.Fatal(err)
	}
	return svc.ID
}

func createManualIncident(t *testing.T, srv *testServer, cookie, serviceID, title, severity string) incidentBody {
	t.Helper()
	res := doJSON(t, srv, cookie, "POST", "/api/v1/incidents", map[string]any{
		"service_id": serviceID,
		"title":      title,
		"severity":   severity,
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create incident got %d body %s", res.Code, res.Body.String())
	}
	var inc incidentBody
	if err := json.Unmarshal(res.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}
	return inc
}

func assertIncidentEvent(t *testing.T, srv *testServer, incidentID, action, source string) {
	t.Helper()
	var gotAction, gotSource string
	var actorID *string
	err := srv.DB.QueryRow(context.Background(), `
		select action, source, actor_id::text
		from incident_events
		where incident_id = $1 and action = $2
		order by created_at desc
		limit 1
	`, incidentID, action).Scan(&gotAction, &gotSource, &actorID)
	if err != nil {
		t.Fatalf("event %s: %v", action, err)
	}
	if gotSource != source {
		t.Fatalf("event %s source = %s, want %s", action, gotSource, source)
	}
	if actorID == nil || *actorID == "" {
		t.Fatalf("event %s missing actor", action)
	}
}

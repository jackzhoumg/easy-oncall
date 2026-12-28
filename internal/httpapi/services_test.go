package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/config"
)

func TestMemberCannotCreateService(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, memberCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "checkout",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if res.Code != 403 {
		t.Fatalf("got %d", res.Code)
	}
}

func TestMemberWriteForbiddenOnUsersTeamsServicesPolicies(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	cases := []struct {
		method string
		path   string
		body   map[string]any
	}{
		{"POST", "/api/v1/users", map[string]any{"username": "alice", "password": "alice-pass", "display_name": "Alice", "role": "member"}},
		{"POST", "/api/v1/teams", map[string]any{"name": "sre"}},
		{"POST", "/api/v1/services", map[string]any{"name": "checkout", "escalation_policy_id": srv.AdminPolicyID}},
		{"POST", "/api/v1/escalation-policies", map[string]any{"name": "p1", "steps": []map[string]any{}}},
	}
	for _, tc := range cases {
		res := doJSON(t, srv, memberCookie, tc.method, tc.path, tc.body)
		if res.Code != http.StatusForbidden {
			t.Fatalf("%s %s got %d body %s", tc.method, tc.path, res.Code, res.Body.String())
		}
	}
}

func TestMemberCannotUpdateOrDeleteConfig(t *testing.T) {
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

	put := doJSON(t, srv, memberCookie, "PUT", "/api/v1/services/"+svc.ID, map[string]any{
		"name": "checkout-2",
	})
	if put.Code != http.StatusForbidden {
		t.Fatalf("member PUT got %d", put.Code)
	}
	del := doJSON(t, srv, memberCookie, "DELETE", "/api/v1/services/"+svc.ID, nil)
	if del.Code != http.StatusForbidden {
		t.Fatalf("member DELETE got %d", del.Code)
	}
}

func TestUnauthenticatedWriteReturns401(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", "POST", "/api/v1/services", map[string]any{
		"name":                 "checkout",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", res.Code)
	}
}

func TestAdminCanCreateUserTeamPolicyAndService(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	userRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username":     "alice",
		"password":     "alice-pass",
		"display_name": "Alice",
		"role":         "member",
	})
	if userRes.Code != http.StatusCreated {
		t.Fatalf("create user got %d body %s", userRes.Code, userRes.Body.String())
	}
	var user struct {
		ID           string `json:"id"`
		Username     string `json:"username"`
		Role         string `json:"role"`
		DisplayName  string `json:"display_name"`
		PasswordHash string `json:"password_hash"`
	}
	if err := json.Unmarshal(userRes.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.ID == "" || user.Username != "alice" || user.Role != "member" || user.DisplayName != "Alice" {
		t.Fatalf("unexpected user %+v", user)
	}
	if user.PasswordHash != "" {
		t.Fatal("password_hash must not be returned")
	}

	var storedHash string
	if err := srv.DB.QueryRow(context.Background(), `select password_hash from users where username='alice'`).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash == "alice-pass" || storedHash == "" {
		t.Fatal("password must be hashed")
	}

	loginAlice := doJSON(t, srv, "", "POST", "/api/v1/login", map[string]any{
		"username": "alice",
		"password": "alice-pass",
	})
	if loginAlice.Code != http.StatusOK {
		t.Fatalf("created user login got %d", loginAlice.Code)
	}

	teamRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/teams", map[string]any{
		"name":       "sre",
		"member_ids": []string{user.ID},
	})
	if teamRes.Code != http.StatusCreated {
		t.Fatalf("create team got %d body %s", teamRes.Code, teamRes.Body.String())
	}
	var team struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		MemberIDs []string `json:"member_ids"`
	}
	if err := json.Unmarshal(teamRes.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if team.ID == "" || team.Name != "sre" || len(team.MemberIDs) != 1 || team.MemberIDs[0] != user.ID {
		t.Fatalf("unexpected team %+v", team)
	}

	adminID := lookupUserID(t, srv, "admin")
	policyRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "checkout-policy",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
			{"step_order": 2, "wait_seconds": 300, "target_type": "team", "target_id": team.ID},
		},
	})
	if policyRes.Code != http.StatusCreated {
		t.Fatalf("create policy got %d body %s", policyRes.Code, policyRes.Body.String())
	}
	var policy struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Steps []struct {
			StepOrder  int    `json:"step_order"`
			TargetType string `json:"target_type"`
			TargetID   string `json:"target_id"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(policyRes.Body.Bytes(), &policy); err != nil {
		t.Fatal(err)
	}
	if policy.ID == "" || policy.Name != "checkout-policy" || len(policy.Steps) != 2 {
		t.Fatalf("unexpected policy %+v", policy)
	}
	if policy.Steps[1].TargetType != "team" || policy.Steps[1].TargetID != team.ID {
		t.Fatalf("expected team step, got %+v", policy.Steps[1])
	}

	svcRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "checkout",
		"escalation_policy_id": policy.ID,
	})
	if svcRes.Code != http.StatusCreated {
		t.Fatalf("create service got %d body %s", svcRes.Code, svcRes.Body.String())
	}
	var svc struct {
		ID                 string `json:"id"`
		Name               string `json:"name"`
		EscalationPolicyID string `json:"escalation_policy_id"`
	}
	if err := json.Unmarshal(svcRes.Body.Bytes(), &svc); err != nil {
		t.Fatal(err)
	}
	if svc.ID == "" || svc.Name != "checkout" || svc.EscalationPolicyID != policy.ID {
		t.Fatalf("unexpected service %+v", svc)
	}
}

func TestTeamCanContainMultipleUsers(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")

	res := doJSON(t, srv, adminCookie, "POST", "/api/v1/teams", map[string]any{
		"name":       "platform",
		"member_ids": []string{adminID, memberID},
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
	var team struct {
		ID        string   `json:"id"`
		MemberIDs []string `json:"member_ids"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if len(team.MemberIDs) != 2 {
		t.Fatalf("member_ids = %v", team.MemberIDs)
	}

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/teams/"+team.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get team got %d", got.Code)
	}
	if err := json.Unmarshal(got.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if len(team.MemberIDs) != 2 {
		t.Fatalf("get member_ids = %v", team.MemberIDs)
	}
}

func TestCreateServiceRequiresExistingPolicy(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	res := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "checkout",
		"escalation_policy_id": "00000000-0000-0000-0000-000000000001",
	})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestDeleteServiceConflictWhenOpenIncidentOrEnabledIntegration(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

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

	ctx := context.Background()
	if _, err := srv.DB.Exec(ctx, `
		insert into incidents (service_id, fingerprint, title, severity, status)
		values ($1, 'fp-1', 'HighError', 'P1', 'Triggered')`, svc.ID); err != nil {
		t.Fatal(err)
	}
	conflict := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc.ID, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("open incident delete got %d body %s", conflict.Code, conflict.Body.String())
	}

	if _, err := srv.DB.Exec(ctx, `update incidents set status='Resolved' where service_id=$1`, svc.ID); err != nil {
		t.Fatal(err)
	}
	conflict = doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc.ID, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("resolved incident delete got %d body %s", conflict.Code, conflict.Body.String())
	}
	var remaining int
	if err := srv.DB.QueryRow(ctx, `select count(*) from incidents where service_id=$1`, svc.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("resolved incident history was deleted, remaining=%d", remaining)
	}

	svc2Res := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "payments",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if svc2Res.Code != http.StatusCreated {
		t.Fatalf("create second service got %d body %s", svc2Res.Code, svc2Res.Body.String())
	}
	var svc2 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(svc2Res.Body.Bytes(), &svc2); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `
		insert into integrations (name, type, key_hash, key_suffix, default_service_id, enabled)
		values ('hook', 'webhook', 'hash-1', 'abcd', $1, true)`, svc2.ID); err != nil {
		t.Fatal(err)
	}
	conflict = doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc2.ID, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("enabled integration delete got %d body %s", conflict.Code, conflict.Body.String())
	}

	if _, err := srv.DB.Exec(ctx, `update integrations set enabled=false where default_service_id=$1`, svc2.ID); err != nil {
		t.Fatal(err)
	}
	conflict = doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc2.ID, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("disabled integration still referencing service delete got %d body %s", conflict.Code, conflict.Body.String())
	}

	svc3Res := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "search",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if svc3Res.Code != http.StatusCreated {
		t.Fatalf("create unused service got %d body %s", svc3Res.Code, svc3Res.Body.String())
	}
	var svc3 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(svc3Res.Body.Bytes(), &svc3); err != nil {
		t.Fatal(err)
	}
	ok := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc3.ID, nil)
	if ok.Code != http.StatusNoContent && ok.Code != http.StatusOK {
		t.Fatalf("delete unused service got %d body %s", ok.Code, ok.Body.String())
	}
}

func TestDeleteServiceConflictWhenAlertOrSilenceRemains(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()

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

	var integrationID string
	if err := srv.DB.QueryRow(ctx, `
		insert into integrations (name, type, key_hash, key_suffix, enabled)
		values ('hook-alert', 'webhook', 'hash-alert', 'efgh', false)
		returning id::text`).Scan(&integrationID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `
		insert into alerts (integration_id, fingerprint, service_id, title, severity, status, starts_at, last_seen_at)
		values ($1, 'fp-alert', $2, 'HighError', 'P1', 'resolved', now(), now())`, integrationID, svc.ID); err != nil {
		t.Fatal(err)
	}
	conflict := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc.ID, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("alert history delete got %d body %s", conflict.Code, conflict.Body.String())
	}
	var alertCount int
	if err := srv.DB.QueryRow(ctx, `select count(*) from alerts where service_id=$1`, svc.ID).Scan(&alertCount); err != nil {
		t.Fatal(err)
	}
	if alertCount != 1 {
		t.Fatalf("alert history was deleted, remaining=%d", alertCount)
	}

	svc2Res := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name":                 "payments",
		"escalation_policy_id": srv.AdminPolicyID,
	})
	if svc2Res.Code != http.StatusCreated {
		t.Fatalf("create second service got %d body %s", svc2Res.Code, svc2Res.Body.String())
	}
	var svc2 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(svc2Res.Body.Bytes(), &svc2); err != nil {
		t.Fatal(err)
	}
	adminID := lookupUserID(t, srv, "admin")
	if _, err := srv.DB.Exec(ctx, `
		insert into silences (service_id, starts_at, ends_at, created_by)
		values ($1, now(), now() + interval '1 hour', $2)`, svc2.ID, adminID); err != nil {
		t.Fatal(err)
	}
	conflict = doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+svc2.ID, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("silence still referencing service delete got %d body %s", conflict.Code, conflict.Body.String())
	}
}

func TestBootstrapCreatesUnroutedServiceAndAdminPolicy(t *testing.T) {
	srv := newTestServer(t)
	ctx := context.Background()

	var serviceName string
	var policyID pgtype.UUID
	err := srv.DB.QueryRow(ctx, `
		select s.name, s.escalation_policy_id
		from services s
		where s.name = 'unrouted'`).Scan(&serviceName, &policyID)
	if err != nil {
		t.Fatalf("unrouted service missing: %v", err)
	}

	var targetType string
	var targetID pgtype.UUID
	err = srv.DB.QueryRow(ctx, `
		select target_type, target_id
		from escalation_steps
		where policy_id = $1
		order by step_order
		limit 1`, policyID).Scan(&targetType, &targetID)
	if err != nil {
		t.Fatalf("admin policy step missing: %v", err)
	}
	if targetType != "user" {
		t.Fatalf("target_type = %s, want user", targetType)
	}
	adminID := lookupUserID(t, srv, "admin")
	if formatUUID(targetID) != adminID {
		t.Fatalf("policy target %s, want admin %s", formatUUID(targetID), adminID)
	}
}

func TestAdminCRUDReadUpdateDelete(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	list := doJSON(t, srv, adminCookie, "GET", "/api/v1/users", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list users got %d", list.Code)
	}
	var listed struct {
		Items    []map[string]any `json:"items"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
		Total    int              `json:"total"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatalf("list users must be paginated object: %v body %s", err, list.Body.String())
	}
	if listed.Page != 1 || listed.PageSize != 20 || listed.Total < 1 || len(listed.Items) < 1 {
		t.Fatalf("unexpected list payload %+v", listed)
	}

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username":     "bob",
		"password":     "bob-pass",
		"display_name": "Bob",
		"role":         "member",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create user got %d body %s", created.Code, created.Body.String())
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/users/"+user.ID, map[string]any{
		"display_name": "Bobby",
		"role":         "member",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update user got %d body %s", updated.Code, updated.Body.String())
	}

	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/users/"+user.ID, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get user got %d", got.Code)
	}
	var body struct {
		DisplayName string `json:"display_name"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.DisplayName != "Bobby" {
		t.Fatalf("display_name = %s", body.DisplayName)
	}

	deleted := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/users/"+user.ID, nil)
	if deleted.Code != http.StatusNoContent && deleted.Code != http.StatusOK {
		t.Fatalf("delete user got %d body %s", deleted.Code, deleted.Body.String())
	}
}

func lookupUserID(t *testing.T, srv *testServer, username string) string {
	t.Helper()
	var id pgtype.UUID
	if err := srv.DB.QueryRow(context.Background(), `select id from users where username=$1`, username).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return formatUUID(id)
}

type paginatedList struct {
	Items    []map[string]any `json:"items"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Total    int              `json:"total"`
}

func decodePaginatedList(t *testing.T, res jsonResult) paginatedList {
	t.Helper()
	if res.Code != http.StatusOK {
		t.Fatalf("list got %d body %s", res.Code, res.Body.String())
	}
	var listed paginatedList
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatalf("list must be paginated object: %v body %s", err, res.Body.String())
	}
	return listed
}

func TestConfigListsPaginateAndDefaultUpdatedAtDesc(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()

	for _, path := range []string{"/api/v1/users", "/api/v1/teams", "/api/v1/services", "/api/v1/escalation-policies"} {
		listed := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", path, nil))
		if listed.Page != 1 || listed.PageSize != 20 {
			t.Fatalf("%s default page=%d page_size=%d", path, listed.Page, listed.PageSize)
		}
		if listed.Items == nil {
			t.Fatalf("%s items must be an array, got %+v", path, listed)
		}
	}

	first := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "older", "password": "older-pass", "display_name": "Older", "role": "member",
	})
	if first.Code != http.StatusCreated {
		t.Fatalf("create older user got %d body %s", first.Code, first.Body.String())
	}
	var older struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &older); err != nil {
		t.Fatal(err)
	}
	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "newer", "password": "newer-pass", "display_name": "Newer", "role": "member",
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("create newer user got %d body %s", second.Code, second.Body.String())
	}
	var newer struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &newer); err != nil {
		t.Fatal(err)
	}

	if _, err := srv.DB.Exec(ctx, `update users set updated_at = now() - interval '2 minutes' where id = $1`, older.ID); err != nil {
		t.Fatalf("users.updated_at missing: %v", err)
	}
	if _, err := srv.DB.Exec(ctx, `update users set updated_at = now() - interval '1 minute' where id = $1`, newer.ID); err != nil {
		t.Fatal(err)
	}
	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/users/"+older.ID, map[string]any{
		"display_name": "Older Updated",
		"role":         "member",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update older user got %d body %s", updated.Code, updated.Body.String())
	}

	page1 := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/users?page=1&page_size=2", nil))
	if page1.Page != 1 || page1.PageSize != 2 || page1.Total < 4 || len(page1.Items) != 2 {
		t.Fatalf("users page1 = %+v", page1)
	}
	if page1.Items[0]["id"] != older.ID {
		t.Fatalf("users not ordered by updated_at desc: first=%v want %s", page1.Items[0]["id"], older.ID)
	}
	page2 := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/users?page=2&page_size=2", nil))
	if page2.Page != 2 || page2.PageSize != 2 || len(page2.Items) != 2 {
		t.Fatalf("users page2 = %+v", page2)
	}

	teamA := doJSON(t, srv, adminCookie, "POST", "/api/v1/teams", map[string]any{"name": "team-a"})
	teamB := doJSON(t, srv, adminCookie, "POST", "/api/v1/teams", map[string]any{"name": "team-b"})
	if teamA.Code != http.StatusCreated || teamB.Code != http.StatusCreated {
		t.Fatalf("create teams got %d %d", teamA.Code, teamB.Code)
	}
	var createdTeamA, createdTeamB struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(teamA.Body.Bytes(), &createdTeamA); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(teamB.Body.Bytes(), &createdTeamB); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `update teams set updated_at = now() - interval '2 minutes' where id = $1`, createdTeamA.ID); err != nil {
		t.Fatalf("teams.updated_at missing: %v", err)
	}
	if put := doJSON(t, srv, adminCookie, "PUT", "/api/v1/teams/"+createdTeamA.ID, map[string]any{"name": "team-a"}); put.Code != http.StatusOK {
		t.Fatalf("touch team got %d body %s", put.Code, put.Body.String())
	}
	teams := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/teams?page_size=1", nil))
	if teams.Page != 1 || teams.PageSize != 1 || teams.Total < 2 || len(teams.Items) != 1 {
		t.Fatalf("teams page = %+v", teams)
	}
	if teams.Items[0]["id"] != createdTeamA.ID {
		t.Fatalf("teams not ordered by updated_at desc: first=%v want %s", teams.Items[0]["id"], createdTeamA.ID)
	}

	svcA := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name": "svc-a", "escalation_policy_id": srv.AdminPolicyID,
	})
	svcB := doJSON(t, srv, adminCookie, "POST", "/api/v1/services", map[string]any{
		"name": "svc-b", "escalation_policy_id": srv.AdminPolicyID,
	})
	if svcA.Code != http.StatusCreated || svcB.Code != http.StatusCreated {
		t.Fatalf("create services got %d %d", svcA.Code, svcB.Code)
	}
	var createdSvcA struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(svcA.Body.Bytes(), &createdSvcA); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `update services set updated_at = now() - interval '2 minutes' where id = $1`, createdSvcA.ID); err != nil {
		t.Fatalf("services.updated_at missing: %v", err)
	}
	if put := doJSON(t, srv, adminCookie, "PUT", "/api/v1/services/"+createdSvcA.ID, map[string]any{"name": "svc-a"}); put.Code != http.StatusOK {
		t.Fatalf("touch service got %d body %s", put.Code, put.Body.String())
	}
	services := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/services?page_size=1", nil))
	if services.Items[0]["id"] != createdSvcA.ID {
		t.Fatalf("services not ordered by updated_at desc: first=%v want %s", services.Items[0]["id"], createdSvcA.ID)
	}

	adminID := lookupUserID(t, srv, "admin")
	polA := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "policy-a",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
		},
	})
	polB := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "policy-b",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
		},
	})
	if polA.Code != http.StatusCreated || polB.Code != http.StatusCreated {
		t.Fatalf("create policies got %d %d body %s %s", polA.Code, polB.Code, polA.Body.String(), polB.Body.String())
	}
	var createdPolA struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(polA.Body.Bytes(), &createdPolA); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `update escalation_policies set updated_at = now() - interval '2 minutes' where id = $1`, createdPolA.ID); err != nil {
		t.Fatalf("escalation_policies.updated_at missing: %v", err)
	}
	if put := doJSON(t, srv, adminCookie, "PUT", "/api/v1/escalation-policies/"+createdPolA.ID, map[string]any{"name": "policy-a"}); put.Code != http.StatusOK {
		t.Fatalf("touch policy got %d body %s", put.Code, put.Body.String())
	}
	policies := decodePaginatedList(t, doJSON(t, srv, adminCookie, "GET", "/api/v1/escalation-policies?page_size=1", nil))
	if policies.Items[0]["id"] != createdPolA.ID {
		t.Fatalf("policies not ordered by updated_at desc: first=%v want %s", policies.Items[0]["id"], createdPolA.ID)
	}
}

func TestProtectBuiltinUnroutedServiceAndAdminOnlyPolicy(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()

	var unroutedID, adminPolicyID string
	if err := srv.DB.QueryRow(ctx, `select id::text, escalation_policy_id::text from services where name='unrouted'`).Scan(&unroutedID, &adminPolicyID); err != nil {
		t.Fatal(err)
	}

	delSvc := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/services/"+unroutedID, nil)
	if delSvc.Code != http.StatusConflict {
		t.Fatalf("delete unrouted got %d body %s", delSvc.Code, delSvc.Body.String())
	}
	rename := doJSON(t, srv, adminCookie, "PUT", "/api/v1/services/"+unroutedID, map[string]any{
		"name": "catchall",
	})
	if rename.Code != http.StatusConflict {
		t.Fatalf("rename unrouted got %d body %s", rename.Code, rename.Body.String())
	}

	adminID := lookupUserID(t, srv, "admin")
	otherPolicy := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "other-policy",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
		},
	})
	if otherPolicy.Code != http.StatusCreated {
		t.Fatalf("create other policy got %d body %s", otherPolicy.Code, otherPolicy.Body.String())
	}
	var other struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(otherPolicy.Body.Bytes(), &other); err != nil {
		t.Fatal(err)
	}
	rebind := doJSON(t, srv, adminCookie, "PUT", "/api/v1/services/"+unroutedID, map[string]any{
		"escalation_policy_id": other.ID,
	})
	if rebind.Code != http.StatusConflict {
		t.Fatalf("rebind unrouted got %d body %s", rebind.Code, rebind.Body.String())
	}

	delPolicy := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/escalation-policies/"+adminPolicyID, nil)
	if delPolicy.Code != http.StatusConflict {
		t.Fatalf("delete admin-only policy got %d body %s", delPolicy.Code, delPolicy.Body.String())
	}

	if _, err := srv.DB.Exec(ctx, `update services set escalation_policy_id=$1 where id=$2`, other.ID, unroutedID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `update escalation_steps set target_id=$1 where policy_id=$2`, lookupUserID(t, srv, "member"), adminPolicyID); err != nil {
		t.Fatal(err)
	}
	cfg := srvConfig(t)
	api := New(cfg, srv.DB)
	if err := api.BootstrapDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	var boundPolicy, targetType, targetID string
	if err := srv.DB.QueryRow(ctx, `
		select s.escalation_policy_id::text, st.target_type, st.target_id::text
		from services s
		join escalation_steps st on st.policy_id = s.escalation_policy_id
		where s.name='unrouted'
		order by st.step_order
		limit 1`).Scan(&boundPolicy, &targetType, &targetID); err != nil {
		t.Fatal(err)
	}
	if boundPolicy != adminPolicyID {
		t.Fatalf("unrouted policy = %s, want admin-only %s", boundPolicy, adminPolicyID)
	}
	if targetType != "user" || targetID != adminID {
		t.Fatalf("admin-only first step = %s %s, want user %s", targetType, targetID, adminID)
	}
}

func TestDeleteUserOrTeamConflictWhenEscalationTargetRemains(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "oncall", "password": "oncall-pass", "display_name": "Oncall", "role": "member",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create user got %d body %s", created.Code, created.Body.String())
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	teamRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/teams", map[string]any{
		"name": "oncall-team", "member_ids": []string{user.ID},
	})
	if teamRes.Code != http.StatusCreated {
		t.Fatalf("create team got %d body %s", teamRes.Code, teamRes.Body.String())
	}
	var team struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(teamRes.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}

	userPolicy := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "user-target",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": user.ID},
		},
	})
	if userPolicy.Code != http.StatusCreated {
		t.Fatalf("create user policy got %d body %s", userPolicy.Code, userPolicy.Body.String())
	}
	delUser := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/users/"+user.ID, nil)
	if delUser.Code != http.StatusConflict {
		t.Fatalf("delete referenced user got %d body %s", delUser.Code, delUser.Body.String())
	}

	teamPolicy := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "team-target",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "team", "target_id": team.ID},
		},
	})
	if teamPolicy.Code != http.StatusCreated {
		t.Fatalf("create team policy got %d body %s", teamPolicy.Code, teamPolicy.Body.String())
	}
	delTeam := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/teams/"+team.ID, nil)
	if delTeam.Code != http.StatusConflict {
		t.Fatalf("delete referenced team got %d body %s", delTeam.Code, delTeam.Body.String())
	}
}

func TestCannotDeleteOrDemoteLastAdmin(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")

	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/users/"+adminID, nil)
	if del.Code != http.StatusConflict {
		t.Fatalf("delete last admin got %d body %s", del.Code, del.Body.String())
	}
	demote := doJSON(t, srv, adminCookie, "PUT", "/api/v1/users/"+adminID, map[string]any{
		"display_name": "Admin",
		"role":         "member",
	})
	if demote.Code != http.StatusConflict {
		t.Fatalf("demote last admin got %d body %s", demote.Code, demote.Body.String())
	}

	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "admin2", "password": "admin2-pass", "display_name": "Admin Two", "role": "admin",
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("create second admin got %d body %s", second.Code, second.Body.String())
	}
	ok := doJSON(t, srv, adminCookie, "PUT", "/api/v1/users/"+adminID, map[string]any{
		"display_name": "Admin",
		"role":         "member",
	})
	if ok.Code != http.StatusOK {
		t.Fatalf("demote non-last admin got %d body %s", ok.Code, ok.Body.String())
	}
}

func TestBootstrapRebindsAdminOnlyPolicyToCurrentAdmin(t *testing.T) {
	srv := newTestServer(t)
	ctx := context.Background()
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")

	if _, err := srv.DB.Exec(ctx, `
		update escalation_steps
		set target_id = $1
		where policy_id = (select id from escalation_policies where name='admin-only')`, memberID); err != nil {
		t.Fatal(err)
	}
	api := New(srvConfig(t), srv.DB)
	if err := api.BootstrapDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	var targetID string
	if err := srv.DB.QueryRow(ctx, `
		select target_id::text
		from escalation_steps
		where policy_id = (select id from escalation_policies where name='admin-only')
		order by step_order
		limit 1`).Scan(&targetID); err != nil {
		t.Fatal(err)
	}
	if targetID != adminID {
		t.Fatalf("rebound target = %s, want admin %s", targetID, adminID)
	}
}

func TestUpdateTeamOmittingMemberIDsKeepsMembers(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/teams", map[string]any{
		"name":       "sre",
		"member_ids": []string{adminID, memberID},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create team got %d body %s", created.Code, created.Body.String())
	}
	var team struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		MemberIDs []string `json:"member_ids"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/teams/"+team.ID, map[string]any{
		"name": "sre-renamed",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update team got %d body %s", updated.Code, updated.Body.String())
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/teams/"+team.ID, nil)
	if err := json.Unmarshal(got.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if team.Name != "sre-renamed" {
		t.Fatalf("name = %s", team.Name)
	}
	if len(team.MemberIDs) != 2 {
		t.Fatalf("omitted member_ids cleared members: %v", team.MemberIDs)
	}

	cleared := doJSON(t, srv, adminCookie, "PUT", "/api/v1/teams/"+team.ID, map[string]any{
		"name":       "sre-renamed",
		"member_ids": []string{},
	})
	if cleared.Code != http.StatusOK {
		t.Fatalf("explicit empty member_ids got %d body %s", cleared.Code, cleared.Body.String())
	}
	if err := json.Unmarshal(cleared.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if len(team.MemberIDs) != 0 {
		t.Fatalf("explicit empty member_ids did not clear: %v", team.MemberIDs)
	}
}

func srvConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		HTTPAddr:          ":0",
		DatabaseURL:       "",
		MasterKey:         "0123456789abcdef0123456789abcdef",
		SessionCookieName: "easy_oncall_session",
	}
}

func TestProtectBuiltinAdminOnlyPolicyUpdates(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")
	ctx := context.Background()

	rename := doJSON(t, srv, adminCookie, "PUT", "/api/v1/escalation-policies/"+srv.AdminPolicyID, map[string]any{
		"name": "renamed-admin-only",
	})
	if rename.Code != http.StatusConflict {
		t.Fatalf("rename admin-only got %d body %s", rename.Code, rename.Body.String())
	}
	var policyName string
	if err := srv.DB.QueryRow(ctx, `select name from escalation_policies where id=$1`, srv.AdminPolicyID).Scan(&policyName); err != nil {
		t.Fatal(err)
	}
	if policyName != "admin-only" {
		t.Fatalf("admin-only renamed to %s", policyName)
	}

	update := doJSON(t, srv, adminCookie, "PUT", "/api/v1/escalation-policies/"+srv.AdminPolicyID, map[string]any{
		"name": "admin-only",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": memberID},
			{"step_order": 2, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
		},
	})
	if update.Code != http.StatusOK {
		t.Fatalf("update admin-only got %d body %s", update.Code, update.Body.String())
	}
	var stepCount int
	var targetType, targetID string
	if err := srv.DB.QueryRow(ctx, `select count(*) from escalation_steps where policy_id=$1`, srv.AdminPolicyID).Scan(&stepCount); err != nil {
		t.Fatal(err)
	}
	if stepCount != 1 {
		t.Fatalf("admin-only steps = %d, want 1", stepCount)
	}
	if err := srv.DB.QueryRow(ctx, `
		select target_type, target_id::text from escalation_steps
		where policy_id=$1 order by step_order limit 1`, srv.AdminPolicyID).Scan(&targetType, &targetID); err != nil {
		t.Fatal(err)
	}
	if targetType != "user" || targetID != adminID {
		t.Fatalf("admin-only step = %s %s, want user %s", targetType, targetID, adminID)
	}
}

func TestUnroutedRebindUsesBuiltinPolicyID(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	adminID := lookupUserID(t, srv, "admin")
	ctx := context.Background()

	var unroutedID string
	if err := srv.DB.QueryRow(ctx, `select id::text from services where name='unrouted'`).Scan(&unroutedID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(ctx, `update escalation_policies set name='legacy-admin-only' where id=$1`, srv.AdminPolicyID); err != nil {
		t.Fatal(err)
	}

	decoy := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "admin-only",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
		},
	})
	if decoy.Code != http.StatusCreated {
		t.Fatalf("create decoy admin-only got %d body %s", decoy.Code, decoy.Body.String())
	}
	var decoyPolicy struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(decoy.Body.Bytes(), &decoyPolicy); err != nil {
		t.Fatal(err)
	}

	rebind := doJSON(t, srv, adminCookie, "PUT", "/api/v1/services/"+unroutedID, map[string]any{
		"escalation_policy_id": decoyPolicy.ID,
	})
	if rebind.Code != http.StatusConflict {
		t.Fatalf("rebind unrouted to decoy got %d body %s", rebind.Code, rebind.Body.String())
	}
	var boundPolicy string
	if err := srv.DB.QueryRow(ctx, `select escalation_policy_id::text from services where id=$1`, unroutedID).Scan(&boundPolicy); err != nil {
		t.Fatal(err)
	}
	if boundPolicy != srv.AdminPolicyID {
		t.Fatalf("unrouted policy = %s, want builtin %s", boundPolicy, srv.AdminPolicyID)
	}
}

func TestBootstrapCollapsesAdminOnlyExtraSteps(t *testing.T) {
	srv := newTestServer(t)
	ctx := context.Background()
	adminID := lookupUserID(t, srv, "admin")
	memberID := lookupUserID(t, srv, "member")

	if _, err := srv.DB.Exec(ctx, `
		insert into escalation_steps (policy_id, step_order, wait_seconds, target_type, target_id)
		values ($1, 2, 300, 'user', $2)`, srv.AdminPolicyID, memberID); err != nil {
		t.Fatal(err)
	}
	api := New(srvConfig(t), srv.DB)
	if err := api.BootstrapDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	var stepCount int
	if err := srv.DB.QueryRow(ctx, `select count(*) from escalation_steps where policy_id=$1`, srv.AdminPolicyID).Scan(&stepCount); err != nil {
		t.Fatal(err)
	}
	if stepCount != 1 {
		t.Fatalf("admin-only steps after bootstrap = %d, want 1", stepCount)
	}
	var targetType, targetID string
	if err := srv.DB.QueryRow(ctx, `
		select target_type, target_id::text from escalation_steps
		where policy_id=$1 order by step_order limit 1`, srv.AdminPolicyID).Scan(&targetType, &targetID); err != nil {
		t.Fatal(err)
	}
	if targetType != "user" || targetID != adminID {
		t.Fatalf("collapsed step = %s %s, want user %s", targetType, targetID, adminID)
	}
}

func TestBootstrapRebindsWhenUsernameAdminDemoted(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()
	adminID := lookupUserID(t, srv, "admin")

	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "admin2", "password": "admin2-pass", "display_name": "Admin Two", "role": "admin",
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("create second admin got %d body %s", second.Code, second.Body.String())
	}
	var admin2 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &admin2); err != nil {
		t.Fatal(err)
	}

	if _, err := srv.DB.Exec(ctx, `update users set role='member' where id=$1`, adminID); err != nil {
		t.Fatal(err)
	}
	api := New(srvConfig(t), srv.DB)
	if err := api.BootstrapDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	var targetType, targetID, role string
	if err := srv.DB.QueryRow(ctx, `
		select st.target_type, st.target_id::text, u.role
		from escalation_steps st
		join users u on u.id = st.target_id
		where st.policy_id=$1
		order by st.step_order
		limit 1`, srv.AdminPolicyID).Scan(&targetType, &targetID, &role); err != nil {
		t.Fatal(err)
	}
	if targetType != "user" || role != "admin" {
		t.Fatalf("rebind target = %s %s role %s, want an admin user", targetType, targetID, role)
	}
	if targetID == adminID {
		t.Fatalf("rebind still targets demoted username admin %s", adminID)
	}
	if targetID != admin2.ID {
		t.Fatalf("rebind target = %s, want remaining admin %s", targetID, admin2.ID)
	}

	var stepCount int
	if err := srv.DB.QueryRow(ctx, `select count(*) from escalation_steps where policy_id=$1`, srv.AdminPolicyID).Scan(&stepCount); err != nil {
		t.Fatal(err)
	}
	if stepCount != 1 {
		t.Fatalf("admin-only steps = %d, want 1", stepCount)
	}
}

func TestDemoteAdminRepairsBuiltinPolicyTarget(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()
	adminID := lookupUserID(t, srv, "admin")

	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "admin2", "password": "admin2-pass", "display_name": "Admin Two", "role": "admin",
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("create second admin got %d body %s", second.Code, second.Body.String())
	}
	var admin2 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &admin2); err != nil {
		t.Fatal(err)
	}

	demote := doJSON(t, srv, adminCookie, "PUT", "/api/v1/users/"+adminID, map[string]any{
		"display_name": "Admin",
		"role":         "member",
	})
	if demote.Code != http.StatusOK {
		t.Fatalf("demote username admin got %d body %s", demote.Code, demote.Body.String())
	}

	var targetType, targetID, role string
	if err := srv.DB.QueryRow(ctx, `
		select st.target_type, st.target_id::text, u.role
		from services s
		join escalation_steps st on st.policy_id = s.escalation_policy_id
		join users u on u.id = st.target_id
		where s.name='unrouted'
		order by st.step_order
		limit 1`).Scan(&targetType, &targetID, &role); err != nil {
		t.Fatal(err)
	}
	if targetType != "user" || role != "admin" || targetID != admin2.ID {
		t.Fatalf("unrouted notify target = %s %s role %s, want admin %s", targetType, targetID, role, admin2.ID)
	}
}

func TestDeleteNotifyAdminRebindsBuiltinPolicy(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()
	adminID := lookupUserID(t, srv, "admin")

	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "admin2", "password": "admin2-pass", "display_name": "Admin Two", "role": "admin",
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("create second admin got %d body %s", second.Code, second.Body.String())
	}
	var admin2 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &admin2); err != nil {
		t.Fatal(err)
	}

	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/users/"+adminID, nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete username admin got %d body %s", del.Code, del.Body.String())
	}

	var targetType, targetID string
	if err := srv.DB.QueryRow(ctx, `
		select target_type, target_id::text
		from escalation_steps
		where policy_id=$1
		order by step_order
		limit 1`, srv.AdminPolicyID).Scan(&targetType, &targetID); err != nil {
		t.Fatal(err)
	}
	if targetType != "user" || targetID != admin2.ID {
		t.Fatalf("builtin step target = %s %s, want remaining admin %s", targetType, targetID, admin2.ID)
	}
}

func TestDeleteUserConflictRollsBackBuiltinRebind(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	ctx := context.Background()
	adminID := lookupUserID(t, srv, "admin")

	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "admin2", "password": "admin2-pass", "display_name": "Admin Two", "role": "admin",
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("create second admin got %d body %s", second.Code, second.Body.String())
	}

	policy := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name": "still-notifies-admin",
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": adminID},
		},
	})
	if policy.Code != http.StatusCreated {
		t.Fatalf("create non-builtin policy got %d body %s", policy.Code, policy.Body.String())
	}

	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/users/"+adminID, nil)
	if del.Code != http.StatusConflict {
		t.Fatalf("delete referenced admin got %d body %s", del.Code, del.Body.String())
	}

	var targetType, targetID string
	if err := srv.DB.QueryRow(ctx, `
		select target_type, target_id::text
		from escalation_steps
		where policy_id=$1
		order by step_order
		limit 1`, srv.AdminPolicyID).Scan(&targetType, &targetID); err != nil {
		t.Fatal(err)
	}
	if targetType != "user" || targetID != adminID {
		t.Fatalf("builtin policy target = %s %s, want original admin %s after failed delete", targetType, targetID, adminID)
	}
}

func TestDeleteUserConflictWhenScheduleParticipantRemains(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "oncall", "password": "oncall-pass", "display_name": "Oncall", "role": "member",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create user got %d body %s", created.Code, created.Body.String())
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	sched := doJSON(t, srv, adminCookie, "POST", "/api/v1/schedules", map[string]any{
		"name":         "primary",
		"rotation":     "weekly",
		"participants": []string{user.ID},
		"starts_at":    "2026-12-28T00:00:00+08:00",
	})
	if sched.Code != http.StatusCreated {
		t.Fatalf("create schedule got %d body %s", sched.Code, sched.Body.String())
	}
	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/users/"+user.ID, nil)
	if del.Code != http.StatusConflict {
		t.Fatalf("delete schedule participant got %d body %s, want 409", del.Code, del.Body.String())
	}
}

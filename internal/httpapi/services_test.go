package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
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

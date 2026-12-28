package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestUnauthenticatedCannotReadStats(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", "GET", "/api/v1/stats/overview", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestMemberCanReadStatsOverview(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	memberCookie := login(t, srv, "member", "member-pass")
	svcID := createTestService(t, srv, adminCookie, "stats-svc")

	now := time.Now().UTC()
	insertStatsAlert(t, srv, svcID, "fp-1", now.Add(-time.Hour))
	insertStatsAlert(t, srv, svcID, "fp-1", now.Add(-50*time.Minute))
	insertStatsIncident(t, srv, svcID, "fp-1", now.Add(-time.Hour), "Triggered", nil, nil, "")

	from := now.Add(-2 * time.Hour).Format(time.RFC3339)
	to := now.Add(time.Hour).Format(time.RFC3339)
	res := doJSON(t, srv, memberCookie, "GET", "/api/v1/stats/overview?from="+from+"&to="+to+"&service_id="+svcID, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
	var body statsOverviewBody
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.AlertCount != 2 || body.IncidentCount != 1 {
		t.Fatalf("counts %+v", body)
	}
	if body.NoiseReduction != 0.5 {
		t.Fatalf("noise_reduction = %v, want 0.5", body.NoiseReduction)
	}
	if len(body.TopFingerprints) != 1 || body.TopFingerprints[0].Fingerprint != "fp-1" || body.TopFingerprints[0].Count != 2 {
		t.Fatalf("top_fingerprints = %+v", body.TopFingerprints)
	}
}

func TestStatsOverviewDefaultWindowIsLastSevenDays(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "window-svc")
	now := time.Now().UTC()
	insertStatsIncident(t, srv, svcID, "recent", now.Add(-24*time.Hour), "Triggered", nil, nil, "")
	insertStatsIncident(t, srv, svcID, "old", now.Add(-10*24*time.Hour), "Triggered", nil, nil, "")

	res := doJSON(t, srv, adminCookie, "GET", "/api/v1/stats/overview", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
	var body statsOverviewBody
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.IncidentCount != 1 {
		t.Fatalf("incident_count = %d, want 1 in default 7-day window", body.IncidentCount)
	}
}

func TestStatsOverviewRejectsInvalidTime(t *testing.T) {
	srv := newTestServer(t)
	cookie := login(t, srv, "admin", "admin-pass")
	res := doJSON(t, srv, cookie, "GET", "/api/v1/stats/overview?from=yesterday", nil)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("got %d body %s, want 400", res.Code, res.Body.String())
	}
}

func TestStatsQueryFailureReturns500AndLeavesIncidentsUsable(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "fail-svc")
	inc := createManualIncident(t, srv, adminCookie, svcID, "still works", "P2")

	if _, err := srv.DB.Exec(context.Background(), `alter table alerts rename to alerts_stats_bak`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = srv.DB.Exec(context.Background(), `alter table if exists alerts_stats_bak rename to alerts`)
	})

	res := doJSON(t, srv, adminCookie, "GET", "/api/v1/stats/overview", nil)
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("stats got %d body %s, want 500", res.Code, res.Body.String())
	}

	listed := doJSON(t, srv, adminCookie, "GET", "/api/v1/incidents", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("incident list got %d body %s", listed.Code, listed.Body.String())
	}
	acked := doJSON(t, srv, adminCookie, "POST", "/api/v1/incidents/"+inc.ID+"/ack", map[string]any{
		"version": inc.Version,
	})
	if acked.Code != http.StatusOK {
		t.Fatalf("ack got %d body %s", acked.Code, acked.Body.String())
	}
}

type statsOverviewBody struct {
	AlertCount      int64   `json:"alert_count"`
	IncidentCount   int64   `json:"incident_count"`
	NoiseReduction  float64 `json:"noise_reduction"`
	MTTASeconds     float64 `json:"mtta_seconds"`
	MTTRSeconds     float64 `json:"mttr_seconds"`
	AckRate         float64 `json:"ack_rate"`
	EscalateRate    float64 `json:"escalate_rate"`
	AutoResolveRate float64 `json:"auto_resolve_rate"`
	TopFingerprints []struct {
		Fingerprint string `json:"fingerprint"`
		Count       int64  `json:"count"`
	} `json:"top_fingerprints"`
	UserStats []struct {
		UserID           string  `json:"user_id"`
		AckCount         int64   `json:"ack_count"`
		AvgHandleSeconds float64 `json:"avg_handle_seconds"`
	} `json:"user_stats"`
}

func insertStatsAlert(t *testing.T, srv *testServer, serviceID, fingerprint string, at time.Time) {
	t.Helper()
	var integrationID string
	err := srv.DB.QueryRow(context.Background(), `
		insert into integrations (name, type, key_hash, key_suffix, default_service_id, enabled)
		values ($1, 'webhook', $2, 'sufx', $3, true)
		returning id
	`, "hook-"+fingerprint+at.Format("150405.000"), "hash-"+fingerprint+at.String(), serviceID).Scan(&integrationID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(context.Background(), `
		insert into alerts (integration_id, event_id, fingerprint, service_id, title, severity, status, starts_at, last_seen_at)
		values ($1, $2, $3, $4, $3, 'P2', 'firing', $5, $5)
	`, integrationID, fingerprint+"-"+at.Format(time.RFC3339Nano), fingerprint, serviceID, at); err != nil {
		t.Fatal(err)
	}
}

func insertStatsIncident(t *testing.T, srv *testServer, serviceID, fingerprint string, created time.Time, status string, acked, resolved *time.Time, reason string) {
	t.Helper()
	var ackedAt, resolvedAt, resolveReason any
	if acked != nil {
		ackedAt = *acked
	}
	if resolved != nil {
		resolvedAt = *resolved
	}
	if reason != "" {
		resolveReason = reason
	}
	if _, err := srv.DB.Exec(context.Background(), `
		insert into incidents (service_id, fingerprint, title, severity, status, acknowledged_at, resolved_at, resolve_reason, created_at, updated_at)
		values ($1,$2,$2,'P2',$3,$4,$5,$6,$7,$7)
	`, serviceID, fingerprint, status, ackedAt, resolvedAt, resolveReason, created); err != nil {
		t.Fatal(err)
	}
}

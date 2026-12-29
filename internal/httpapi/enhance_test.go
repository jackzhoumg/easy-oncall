package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestMemberCannotCreateInhibitionOrKB(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	inhibit := doJSON(t, srv, memberCookie, "POST", "/api/v1/inhibition-rules", map[string]any{
		"name":            "node-down",
		"source_matchers": map[string]string{"alertname": "NodeDown"},
		"target_matchers": map[string]string{"alertname": "PodCrash"},
		"equal_labels":    []string{"node"},
	})
	if inhibit.Code != http.StatusForbidden {
		t.Fatalf("inhibition got %d body %s", inhibit.Code, inhibit.Body.String())
	}
	kb := doJSON(t, srv, memberCookie, "POST", "/api/v1/kb-articles", map[string]any{
		"title": "重启服务",
		"body":  "先看日志再重启",
	})
	if kb.Code != http.StatusForbidden {
		t.Fatalf("kb got %d body %s", kb.Code, kb.Body.String())
	}
}

func TestAdminInhibitionAndKBCRUD(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	svcID := createTestService(t, srv, adminCookie, "checkout")

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/inhibition-rules", map[string]any{
		"name":            "node-covers-pod",
		"source_matchers": map[string]string{"alertname": "NodeDown"},
		"target_matchers": map[string]string{"alertname": "PodCrash"},
		"equal_labels":    []string{"node"},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create inhibition got %d body %s", created.Code, created.Body.String())
	}
	var rule inhibitionResponse
	if err := json.Unmarshal(created.Body.Bytes(), &rule); err != nil {
		t.Fatal(err)
	}
	if rule.Name != "node-covers-pod" || !rule.Enabled {
		t.Fatalf("unexpected rule %+v", rule)
	}

	listed := doJSON(t, srv, adminCookie, "GET", "/api/v1/inhibition-rules", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list inhibition got %d body %s", listed.Code, listed.Body.String())
	}

	article := doJSON(t, srv, adminCookie, "POST", "/api/v1/kb-articles", map[string]any{
		"title":      "处理 HighError",
		"body":       "先看错误率和最近发布",
		"service_id": svcID,
		"matchers":   map[string]string{"alertname": "HighError"},
	})
	if article.Code != http.StatusCreated {
		t.Fatalf("create kb got %d body %s", article.Code, article.Body.String())
	}
	var kb kbResponse
	if err := json.Unmarshal(article.Body.Bytes(), &kb); err != nil {
		t.Fatal(err)
	}

	inc := createManualIncident(t, srv, adminCookie, svcID, "HighError", "P2")
	detail := doJSON(t, srv, adminCookie, "GET", "/api/v1/incidents/"+inc.ID, nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("detail got %d body %s", detail.Code, detail.Body.String())
	}
	var body struct {
		Recommendations []kbResponse `json:"recommendations"`
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	// 人工建单没有 alertname，所以按 alertname=HighError 的文章不应推荐。
	if len(body.Recommendations) != 0 {
		t.Fatalf("manual incident recommendations = %+v, want empty", body.Recommendations)
	}

	matched := doJSON(t, srv, adminCookie, "POST", "/api/v1/kb-articles", map[string]any{
		"title":      "人工故障处理",
		"body":       "先确认影响面",
		"service_id": svcID,
		"matchers":   map[string]string{"title": "HighError"},
	})
	if matched.Code != http.StatusCreated {
		t.Fatalf("create matching kb got %d body %s", matched.Code, matched.Body.String())
	}
	detail = doJSON(t, srv, adminCookie, "GET", "/api/v1/incidents/"+inc.ID, nil)
	if err := json.Unmarshal(detail.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Recommendations) != 1 || body.Recommendations[0].Title != "人工故障处理" {
		t.Fatalf("recommendations = %+v", body.Recommendations)
	}

	deleted := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/inhibition-rules/"+rule.ID, nil)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete inhibition got %d body %s", deleted.Code, deleted.Body.String())
	}
	deletedKB := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/kb-articles/"+kb.ID, nil)
	if deletedKB.Code != http.StatusNoContent {
		t.Fatalf("delete kb got %d body %s", deletedKB.Code, deletedKB.Body.String())
	}
}

func TestWeeklyReportsEnsurePreviousWeek(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	res := doJSON(t, srv, adminCookie, "GET", "/api/v1/reports/weekly", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("weekly got %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		Items []struct {
			ID        string `json:"id"`
			WeekStart string `json:"week_start"`
			WeekEnd   string `json:"week_end"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total < 1 || len(body.Items) < 1 || body.Items[0].ID == "" {
		t.Fatalf("weekly body %+v", body)
	}
}

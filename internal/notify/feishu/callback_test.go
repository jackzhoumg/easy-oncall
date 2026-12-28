package feishu

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppParseCallbackRejectsBadToken(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me"})
	body, _ := json.Marshal(map[string]any{
		"token":     "wrong",
		"type":      "url_verification",
		"challenge": "abc",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	if _, err := app.ParseCallback(req); err == nil {
		t.Fatal("expected token failure")
	}
}

func TestAppParseCallbackURLVerification(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me"})
	body, _ := json.Marshal(map[string]any{
		"token":     "verify-me",
		"type":      "url_verification",
		"challenge": "abc",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	action, err := app.ParseCallback(req)
	if err != nil {
		t.Fatal(err)
	}
	if action.Challenge != "abc" {
		t.Fatalf("challenge %s", action.Challenge)
	}
}

func TestAppParseCallbackMapsAck(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me"})
	payload := map[string]any{
		"schema": "2.0",
		"header": map[string]any{
			"token":      "verify-me",
			"event_type": "card.action.trigger",
		},
		"event": map[string]any{
			"operator": map[string]any{"open_id": "ou_abc"},
			"action": map[string]any{
				"value": map[string]any{
					"incident_id": "inc-2",
					"action":      "ack",
					"version":     1,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	action, err := app.ParseCallback(req)
	if err != nil {
		t.Fatal(err)
	}
	if action.Type != "ack" || action.IncidentID != "inc-2" || action.IMUserID != "ou_abc" || action.Source != "feishu" {
		t.Fatalf("action %+v", action)
	}
}

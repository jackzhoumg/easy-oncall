package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackzhoumg/easy-oncall/internal/notify/feishu"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
)

func TestWeComCallbackRejectsBadSignature(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("channel %d %s", created.Code, created.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature=bad&timestamp=1&nonce=n", bytes.NewReader([]byte(`<xml></xml>`)))
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("bad signature should be rejected, got %d body %s", rec.Code, rec.Body.String())
	}
}

func TestFeishuCallbackRejectsUnmappedUser(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("channel %d %s", created.Code, created.Body.String())
	}
	svcID := createTestService(t, srv, adminCookie, "cb-unmap")
	inc := createManualIncident(t, srv, adminCookie, svcID, "unmap", "P1")

	payload := map[string]any{
		"schema": "2.0",
		"header": map[string]any{"token": "verify-me", "event_type": "card.action.trigger"},
		"event": map[string]any{
			"operator": map[string]any{"open_id": "ou_unknown"},
			"action": map[string]any{
				"value": map[string]any{"incident_id": inc.ID, "action": "ack", "version": inc.Version},
			},
		},
	}
	res := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu", payload)
	if res.Code == http.StatusOK {
		t.Fatalf("unmapped user must be rejected, body %s", res.Body.String())
	}
	var status string
	if err := srv.DB.QueryRow(context.Background(), `select status from incidents where id = $1`, inc.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "Triggered" {
		t.Fatalf("status changed to %s", status)
	}
}

func TestFeishuCallbackAckWritesTimelineAndIsIdempotent(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("channel %d %s", created.Code, created.Body.String())
	}
	if _, err := srv.DB.Exec(context.Background(), `update users set feishu_open_id = 'ou_admin' where username = 'admin'`); err != nil {
		t.Fatal(err)
	}
	svcID := createTestService(t, srv, adminCookie, "cb-ack")
	inc := createManualIncident(t, srv, adminCookie, svcID, "card ack", "P1")

	payload := map[string]any{
		"schema": "2.0",
		"header": map[string]any{"token": "verify-me", "event_type": "card.action.trigger"},
		"event": map[string]any{
			"operator": map[string]any{"open_id": "ou_admin"},
			"action": map[string]any{
				"value": map[string]any{"incident_id": inc.ID, "action": "ack", "version": inc.Version},
			},
		},
	}
	res := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu", payload)
	if res.Code != http.StatusOK {
		t.Fatalf("ack callback got %d body %s", res.Code, res.Body.String())
	}
	assertIncidentEvent(t, srv, inc.ID, "ack", "feishu")

	again := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu", payload)
	if again.Code != http.StatusOK {
		t.Fatalf("idempotent ack got %d body %s", again.Code, again.Body.String())
	}
	var n int
	if err := srv.DB.QueryRow(context.Background(), `select count(*) from incident_events where incident_id = $1 and action = 'ack'`, inc.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("ack events = %d, want 1", n)
	}
}

func TestWeComCallbackAckUsesBoundUser(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("channel %d %s", created.Code, created.Body.String())
	}
	if _, err := srv.DB.Exec(context.Background(), `update users set wecom_userid = 'zhangsan' where username = 'admin'`); err != nil {
		t.Fatal(err)
	}
	svcID := createTestService(t, srv, adminCookie, "cb-wecom")
	inc := createManualIncident(t, srv, adminCookie, svcID, "wecom ack", "P1")

	plain := `<xml>
<FromUserName><![CDATA[zhangsan]]></FromUserName>
<MsgType><![CDATA[event]]></MsgType>
<Event><![CDATA[template_card_event]]></Event>
<EventKey><![CDATA[ack]]></EventKey>
<TaskId><![CDATA[` + inc.ID + `]]></TaskId>
</xml>`
	encrypt, err := wecom.EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := wecom.SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wecom ack got %d body %s", rec.Code, rec.Body.String())
	}
	assertIncidentEvent(t, srv, inc.ID, "ack", "wecom")
}

func TestFeishuCallbackUnboundUserToldToBind(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	svcID := createTestService(t, srv, adminCookie, "cb-bind")
	inc := createManualIncident(t, srv, adminCookie, svcID, "need bind", "P1")
	payload := map[string]any{
		"schema": "2.0",
		"header": map[string]any{"token": "verify-me", "event_type": "card.action.trigger"},
		"event": map[string]any{
			"operator": map[string]any{"open_id": "ou_nobody"},
			"action": map[string]any{
				"value": map[string]any{"incident_id": inc.ID, "action": "ack", "version": inc.Version},
			},
		},
	}
	res := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu", payload)
	if res.Code == http.StatusOK {
		var body map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &body)
		raw := res.Body.String()
		if !containsBindHint(raw) {
			t.Fatalf("unbound callback should tell user to bind, body %s", raw)
		}
		return
	}
	if !containsBindHint(res.Body.String()) {
		t.Fatalf("unbound callback should tell user to bind, status %d body %s", res.Code, res.Body.String())
	}
}

func containsBindHint(s string) bool {
	return bytes.Contains([]byte(s), []byte("绑定")) || bytes.Contains([]byte(s), []byte("bind"))
}

func TestFeishuURLVerificationReturnsChallenge(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	res := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu", map[string]any{
		"token": "verify-me", "type": "url_verification", "challenge": "xyz",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("challenge got %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Challenge != "xyz" {
		t.Fatalf("challenge %s", body.Challenge)
	}
}

var _ = feishu.AppConfig{}

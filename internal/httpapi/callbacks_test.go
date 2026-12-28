package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/feishu"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
)

func platformCallbackToken() string {
	mac := hmac.New(sha256.New, []byte("0123456789abcdef0123456789abcdef"))
	_, _ = mac.Write([]byte("easy-oncall-callback"))
	return hex.EncodeToString(mac.Sum(nil))
}

func callbackURL(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "platform_token=" + platformCallbackToken()
}

func postCallback(t *testing.T, srv *testServer, path string, body any) jsonResult {
	t.Helper()
	return doJSON(t, srv, "", "POST", callbackURL(path), body)
}

func extractEncryptForTest(body string) string {
	const start = "<Encrypt><![CDATA["
	const end = "]]></Encrypt>"
	i := strings.Index(body, start)
	if i < 0 {
		return ""
	}
	rest := body[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func TestCallbacksRejectMissingPlatformToken(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	feishu := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu", map[string]any{
		"token": "verify-me", "type": "url_verification", "challenge": "xyz",
	})
	if feishu.Code == http.StatusOK {
		t.Fatalf("feishu callback without platform token must be rejected, body %s", feishu.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature=bad&timestamp=1&nonce=n", bytes.NewReader([]byte(`<xml></xml>`)))
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("wecom callback without platform token must be rejected, body %s", rec.Body.String())
	}
}

func TestCallbacksRejectInvalidPlatformToken(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	res := doJSON(t, srv, "", "POST", "/api/v1/callbacks/feishu?platform_token=wrong", map[string]any{
		"token": "verify-me", "type": "url_verification", "challenge": "xyz",
	})
	if res.Code == http.StatusOK {
		t.Fatalf("invalid platform token must be rejected, body %s", res.Body.String())
	}
}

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
	req := httptest.NewRequest(http.MethodPost, callbackURL("/api/v1/callbacks/wecom")+"&msg_signature=bad&timestamp=1&nonce=n", bytes.NewReader([]byte(`<xml></xml>`)))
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
	res := postCallback(t, srv, "/api/v1/callbacks/feishu", payload)
	if res.Code == http.StatusOK {
		if !containsBindHint(res.Body.String()) {
			t.Fatalf("unmapped user must be rejected, body %s", res.Body.String())
		}
	} else if res.Code != http.StatusForbidden && res.Code != http.StatusUnauthorized {
		t.Fatalf("unmapped user must be rejected, got %d body %s", res.Code, res.Body.String())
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
	res := postCallback(t, srv, "/api/v1/callbacks/feishu", payload)
	if res.Code != http.StatusOK {
		t.Fatalf("ack callback got %d body %s", res.Code, res.Body.String())
	}
	assertIncidentEvent(t, srv, inc.ID, "ack", "feishu")

	again := postCallback(t, srv, "/api/v1/callbacks/feishu", payload)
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

func TestWeComCallbackPersistsResponseCode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	mux.HandleFunc("/cgi-bin/message/update_template_card", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	})
	wecomSrv := httptest.NewServer(mux)
	t.Cleanup(wecomSrv.Close)
	notify.WeComAPIBase = wecomSrv.URL
	t.Cleanup(func() { notify.WeComAPIBase = "" })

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
	var ch struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(created.Body.Bytes(), &ch)
	if _, err := srv.DB.Exec(context.Background(), `update users set wecom_userid = 'zhangsan' where username = 'admin'`); err != nil {
		t.Fatal(err)
	}
	svcID := createTestService(t, srv, adminCookie, "cb-resp")
	inc := createManualIncident(t, srv, adminCookie, svcID, "wecom resp", "P1")

	var userID string
	if err := srv.DB.QueryRow(context.Background(), `select id from users where username = 'admin'`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(context.Background(), `
		insert into notification_deliveries (incident_id, channel_id, user_id, external_id, status)
		values ($1, $2, $3, 'msg-1', 'sent')
	`, inc.ID, ch.ID, userID); err != nil {
		t.Fatal(err)
	}

	plain := `<xml>
<FromUserName><![CDATA[zhangsan]]></FromUserName>
<MsgType><![CDATA[event]]></MsgType>
<Event><![CDATA[template_card_event]]></Event>
<EventKey><![CDATA[ack|` + inc.ID + `|` + strconv.Itoa(inc.Version) + `]]></EventKey>
<TaskId><![CDATA[` + inc.ID + `_v` + strconv.Itoa(inc.Version) + `]]></TaskId>
<ResponseCode><![CDATA[callback-resp-9]]></ResponseCode>
</xml>`
	encrypt, err := wecom.EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := wecom.SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, callbackURL("/api/v1/callbacks/wecom")+"&msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wecom ack got %d body %s", rec.Code, rec.Body.String())
	}

	var responseCode, externalID string
	if err := srv.DB.QueryRow(context.Background(), `
		select coalesce(response_code, ''), coalesce(external_id, '')
		from notification_deliveries where incident_id = $1
	`, inc.ID).Scan(&responseCode, &externalID); err != nil {
		t.Fatal(err)
	}
	if responseCode != "callback-resp-9" {
		t.Fatalf("stored response_code %q", responseCode)
	}
	if externalID != "msg-1" {
		t.Fatalf("msgid should remain delivery identity, got %q", externalID)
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
<EventKey><![CDATA[ack|` + inc.ID + `|` + strconv.Itoa(inc.Version) + `]]></EventKey>
<TaskId><![CDATA[` + inc.ID + `_v` + strconv.Itoa(inc.Version) + `]]></TaskId>
</xml>`
	encrypt, err := wecom.EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := wecom.SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, callbackURL("/api/v1/callbacks/wecom")+"&msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wecom ack got %d body %s", rec.Code, rec.Body.String())
	}
	assertIncidentEvent(t, srv, inc.ID, "ack", "wecom")
}

func TestFeishuUnboundCallbackReturnsToastProtocol(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	svcID := createTestService(t, srv, adminCookie, "cb-toast")
	inc := createManualIncident(t, srv, adminCookie, svcID, "need bind toast", "P1")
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
	res := postCallback(t, srv, "/api/v1/callbacks/feishu", payload)
	if res.Code != http.StatusOK {
		t.Fatalf("feishu unbound callback must return 200 toast, got %d body %s", res.Code, res.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	toast, _ := body["toast"].(map[string]any)
	if toast == nil {
		t.Fatalf("feishu unbound response must use toast protocol, body %s", res.Body.String())
	}
	content, _ := toast["content"].(string)
	if !containsBindHint(content) && !containsBindHint(res.Body.String()) {
		t.Fatalf("feishu toast must tell user to bind, body %s", res.Body.String())
	}
	if _, ok := body["id"]; ok {
		t.Fatalf("feishu callback must not return incident detail, body %s", res.Body.String())
	}
}

func TestFeishuAckCallbackReturnsToastNotIncidentDetail(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	if _, err := srv.DB.Exec(context.Background(), `update users set feishu_open_id = 'ou_admin' where username = 'admin'`); err != nil {
		t.Fatal(err)
	}
	svcID := createTestService(t, srv, adminCookie, "cb-ack-toast")
	inc := createManualIncident(t, srv, adminCookie, svcID, "ack toast", "P1")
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
	res := postCallback(t, srv, "/api/v1/callbacks/feishu", payload)
	if res.Code != http.StatusOK {
		t.Fatalf("ack callback got %d body %s", res.Code, res.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["toast"]; !ok {
		t.Fatalf("feishu success must return toast protocol, body %s", res.Body.String())
	}
	if _, ok := body["status"]; ok {
		t.Fatalf("feishu success must not return incident detail, body %s", res.Body.String())
	}
}

func TestWeComUnboundCallbackReturnsBindPrompt(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	_ = doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	svcID := createTestService(t, srv, adminCookie, "cb-wecom-bind")
	inc := createManualIncident(t, srv, adminCookie, svcID, "wecom bind", "P1")
	plain := `<xml>
<FromUserName><![CDATA[nobody]]></FromUserName>
<MsgType><![CDATA[event]]></MsgType>
<Event><![CDATA[template_card_event]]></Event>
<EventKey><![CDATA[ack|` + inc.ID + `|` + strconv.Itoa(inc.Version) + `]]></EventKey>
<TaskId><![CDATA[` + inc.ID + `_nobody_v` + strconv.Itoa(inc.Version) + `]]></TaskId>
</xml>`
	encrypt, err := wecom.EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := wecom.SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, callbackURL("/api/v1/callbacks/wecom")+"&msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("wecom unbound callback must return protocol response, got %d body %s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	if strings.Contains(raw, `"error":"unbound"`) {
		t.Fatalf("wecom unbound must not return generic JSON, body %s", raw)
	}
	plainResp := raw
	if enc := extractEncryptForTest(raw); enc != "" {
		decoded, err := wecom.DecryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", enc)
		if err != nil {
			t.Fatal(err)
		}
		plainResp = decoded
	}
	if !containsBindHint(plainResp) {
		t.Fatalf("wecom unbound callback must tell user to bind, body %s", raw)
	}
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
	res := postCallback(t, srv, "/api/v1/callbacks/feishu", payload)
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
	res := postCallback(t, srv, "/api/v1/callbacks/feishu", map[string]any{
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

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

func TestMemberCannotCreateChannel(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, memberCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "bot", "type": "wecom_bot", "webhook_url": "https://example.invalid/hook",
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
}

func TestAdminChannelCRUDHidesPlaintextSecret(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name":        "ops-wecom-bot",
		"type":        "wecom_bot",
		"webhook_url": "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=secret-token",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var ch map[string]any
	if err := json.Unmarshal(created.Body.Bytes(), &ch); err != nil {
		t.Fatal(err)
	}
	if ch["id"] == "" || ch["secret_suffix"] != "oken" {
		t.Fatalf("unexpected create body %+v", ch)
	}
	raw := created.Body.String()
	if strings.Contains(raw, "secret-token") || strings.Contains(raw, "webhook_url") {
		t.Fatalf("plaintext secret leaked: %s", raw)
	}

	id := ch["id"].(string)
	got := doJSON(t, srv, adminCookie, "GET", "/api/v1/channels/"+id, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get got %d body %s", got.Code, got.Body.String())
	}
	if strings.Contains(got.Body.String(), "secret-token") {
		t.Fatal("get leaked plaintext secret")
	}

	listed := doJSON(t, srv, adminCookie, "GET", "/api/v1/channels", nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list got %d", listed.Code)
	}
	var page struct {
		Items    []map[string]any `json:"items"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
		Total    int64            `json:"total"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != 1 {
		t.Fatalf("unexpected list %+v", page)
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/channels/"+id, map[string]any{
		"name": "ops-wecom-bot-2",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("update got %d body %s", updated.Code, updated.Body.String())
	}

	var stored []byte
	if err := srv.DB.QueryRow(context.Background(), `select secret_ciphertext from notification_channels where id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "secret-token") {
		t.Fatal("db stored plaintext secret")
	}

	del := doJSON(t, srv, adminCookie, "DELETE", "/api/v1/channels/"+id, nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete got %d body %s", del.Code, del.Body.String())
	}
}

func TestListChannelsOrdersByUpdatedAtDesc(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	first := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "a", "type": "wecom_bot", "webhook_url": "https://example.invalid/a-token",
	})
	second := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "b", "type": "feishu_bot", "webhook_url": "https://example.invalid/b-token",
	})
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated {
		t.Fatalf("create %d %d", first.Code, second.Code)
	}
	var a, b struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(first.Body.Bytes(), &a)
	_ = json.Unmarshal(second.Body.Bytes(), &b)
	if _, err := srv.DB.Exec(context.Background(), `update notification_channels set updated_at = now() - interval '1 minute' where id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.DB.Exec(context.Background(), `update notification_channels set name = name, updated_at = now() where id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	listed := doJSON(t, srv, adminCookie, "GET", "/api/v1/channels", nil)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) < 2 || page.Items[0]["id"] != a.ID {
		t.Fatalf("channels not ordered by updated_at desc: %+v", page.Items)
	}
}

func TestChannelTestReturnsExplicitSuccessOrFailure(t *testing.T) {
	okHook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(okHook.Close)
	failHook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook"}`))
	}))
	t.Cleanup(failHook.Close)

	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	okCreated := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "ok-bot", "type": "wecom_bot", "webhook_url": okHook.URL,
	})
	var okCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(okCreated.Body.Bytes(), &okCh)
	okRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels/"+okCh.ID+"/test", map[string]any{})
	if okRes.Code != http.StatusOK {
		t.Fatalf("test success status %d body %s", okRes.Code, okRes.Body.String())
	}
	var okBody struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(okRes.Body.Bytes(), &okBody); err != nil {
		t.Fatal(err)
	}
	if !okBody.OK {
		t.Fatalf("expected explicit success, got %+v body %s", okBody, okRes.Body.String())
	}

	failCreated := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "fail-bot", "type": "wecom_bot", "webhook_url": failHook.URL,
	})
	var failCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(failCreated.Body.Bytes(), &failCh)
	failRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels/"+failCh.ID+"/test", map[string]any{})
	if failRes.Code != http.StatusOK && failRes.Code != http.StatusBadGateway {
		t.Fatalf("test failure status %d body %s", failRes.Code, failRes.Body.String())
	}
	var failBody struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(failRes.Body.Bytes(), &failBody); err != nil {
		t.Fatal(err)
	}
	if failBody.OK || failBody.Error == "" {
		t.Fatalf("expected explicit failure, got %+v body %s", failBody, failRes.Body.String())
	}
}

func TestAppChannelTestRequiresBoundAdmin(t *testing.T) {
	var wecomSends, feishuSends int
	wecomMux := http.NewServeMux()
	wecomMux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	wecomMux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		wecomSends++
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","msgid":"msg-test"}`))
	})
	wecomSrv := httptest.NewServer(wecomMux)
	t.Cleanup(wecomSrv.Close)

	feishuMux := http.NewServeMux()
	feishuMux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-xxx","expire":7200}`))
	})
	feishuMux.HandleFunc("/open-apis/im/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		feishuSends++
		_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_test"}}`))
	})
	feishuSrv := httptest.NewServer(feishuMux)
	t.Cleanup(feishuSrv.Close)

	notify.WeComAPIBase = wecomSrv.URL
	notify.FeishuAPIBase = feishuSrv.URL
	t.Cleanup(func() {
		notify.WeComAPIBase = ""
		notify.FeishuAPIBase = ""
	})

	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")

	wecomCreated := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	if wecomCreated.Code != http.StatusCreated {
		t.Fatalf("wecom channel %d %s", wecomCreated.Code, wecomCreated.Body.String())
	}
	var wecomCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(wecomCreated.Body.Bytes(), &wecomCh)
	wecomRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels/"+wecomCh.ID+"/test", map[string]any{})
	if wecomRes.Code != http.StatusOK && wecomRes.Code != http.StatusBadGateway {
		t.Fatalf("wecom unbound test status %d body %s", wecomRes.Code, wecomRes.Body.String())
	}
	var wecomBody struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(wecomRes.Body.Bytes(), &wecomBody); err != nil {
		t.Fatal(err)
	}
	if wecomBody.OK || wecomBody.Error == "" {
		t.Fatalf("unbound admin wecom app test must fail explicitly, got %+v body %s", wecomBody, wecomRes.Body.String())
	}
	if wecomSends != 0 {
		t.Fatalf("unbound admin must not send wecom app message, sends=%d", wecomSends)
	}

	feishuCreated := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	if feishuCreated.Code != http.StatusCreated {
		t.Fatalf("feishu channel %d %s", feishuCreated.Code, feishuCreated.Body.String())
	}
	var feishuCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(feishuCreated.Body.Bytes(), &feishuCh)
	feishuRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels/"+feishuCh.ID+"/test", map[string]any{})
	if feishuRes.Code != http.StatusOK && feishuRes.Code != http.StatusBadGateway {
		t.Fatalf("feishu unbound test status %d body %s", feishuRes.Code, feishuRes.Body.String())
	}
	var feishuBody struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(feishuRes.Body.Bytes(), &feishuBody); err != nil {
		t.Fatal(err)
	}
	if feishuBody.OK || feishuBody.Error == "" {
		t.Fatalf("unbound admin feishu app test must fail explicitly, got %+v body %s", feishuBody, feishuRes.Body.String())
	}
	if feishuSends != 0 {
		t.Fatalf("unbound admin must not send feishu app message, sends=%d", feishuSends)
	}
}

func TestAppChannelTestSendsToBoundAdmin(t *testing.T) {
	var wecomToUser, feishuReceiveID string
	wecomMux := http.NewServeMux()
	wecomMux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	wecomMux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		wecomToUser, _ = payload["touser"].(string)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","msgid":"msg-test"}`))
	})
	wecomSrv := httptest.NewServer(wecomMux)
	t.Cleanup(wecomSrv.Close)

	feishuMux := http.NewServeMux()
	feishuMux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-xxx","expire":7200}`))
	})
	feishuMux.HandleFunc("/open-apis/im/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		feishuReceiveID, _ = payload["receive_id"].(string)
		_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_test"}}`))
	})
	feishuSrv := httptest.NewServer(feishuMux)
	t.Cleanup(feishuSrv.Close)

	notify.WeComAPIBase = wecomSrv.URL
	notify.FeishuAPIBase = feishuSrv.URL
	t.Cleanup(func() {
		notify.WeComAPIBase = ""
		notify.FeishuAPIBase = ""
	})

	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	if _, err := srv.DB.Exec(context.Background(), `update users set wecom_userid = 'zhangsan', feishu_open_id = 'ou_admin' where username = 'admin'`); err != nil {
		t.Fatal(err)
	}

	wecomCreated := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	var wecomCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(wecomCreated.Body.Bytes(), &wecomCh)
	wecomRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels/"+wecomCh.ID+"/test", map[string]any{})
	var wecomBody struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(wecomRes.Body.Bytes(), &wecomBody); err != nil {
		t.Fatal(err)
	}
	if !wecomBody.OK {
		t.Fatalf("bound admin wecom app test should succeed, got %+v body %s", wecomBody, wecomRes.Body.String())
	}
	if wecomToUser != "zhangsan" {
		t.Fatalf("wecom app test touser = %q, want zhangsan", wecomToUser)
	}

	feishuCreated := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	var feishuCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(feishuCreated.Body.Bytes(), &feishuCh)
	feishuRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels/"+feishuCh.ID+"/test", map[string]any{})
	var feishuBody struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(feishuRes.Body.Bytes(), &feishuBody); err != nil {
		t.Fatal(err)
	}
	if !feishuBody.OK {
		t.Fatalf("bound admin feishu app test should succeed, got %+v body %s", feishuBody, feishuRes.Body.String())
	}
	if feishuReceiveID != "ou_admin" {
		t.Fatalf("feishu app test receive_id = %q, want ou_admin", feishuReceiveID)
	}
}

func TestFeishuAppCreateRequiresVerificationToken(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx",
	})
	if created.Code != http.StatusBadRequest {
		t.Fatalf("feishu_app create without verification_token got %d body %s", created.Code, created.Body.String())
	}
}

func TestFeishuAppUpdateRequiresVerificationToken(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "feishu-app", "type": "feishu_app",
		"app_id": "cli_xxx", "app_secret": "app-secret-xxxx", "verification_token": "verify-me",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var ch struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(created.Body.Bytes(), &ch)
	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/channels/"+ch.ID, map[string]any{
		"app_id": "cli_xxx", "app_secret": "rotated-secret-xxxx",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("feishu_app partial update should keep existing verification_token, got %d body %s", updated.Code, updated.Body.String())
	}
}

func TestEscalationPolicyStoresAppAndGroupChannels(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	app := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	bot := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-bot", "type": "wecom_bot", "webhook_url": "https://example.invalid/hook-token",
	})
	if app.Code != http.StatusCreated || bot.Code != http.StatusCreated {
		t.Fatalf("channels %d %s / %d %s", app.Code, app.Body.String(), bot.Code, bot.Body.String())
	}
	var appCh, botCh struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(app.Body.Bytes(), &appCh)
	_ = json.Unmarshal(bot.Body.Bytes(), &botCh)

	userRes := doJSON(t, srv, adminCookie, "POST", "/api/v1/users", map[string]any{
		"username": "alice", "password": "alice-pass", "display_name": "Alice", "role": "member",
	})
	var user struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(userRes.Body.Bytes(), &user)

	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/escalation-policies", map[string]any{
		"name":             "with-channels",
		"app_channel_id":   appCh.ID,
		"group_channel_id": botCh.ID,
		"steps": []map[string]any{
			{"step_order": 1, "wait_seconds": 300, "target_type": "user", "target_id": user.ID},
		},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create policy got %d body %s", created.Code, created.Body.String())
	}
	var policy map[string]any
	if err := json.Unmarshal(created.Body.Bytes(), &policy); err != nil {
		t.Fatal(err)
	}
	if policy["app_channel_id"] != appCh.ID || policy["group_channel_id"] != botCh.ID {
		t.Fatalf("policy channels %+v", policy)
	}
}

func TestWeComAppCreateRequiresTokenAndEncodingAESKey(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
	})
	if created.Code != http.StatusBadRequest {
		t.Fatalf("wecom_app create without token/encoding_aes_key got %d body %s", created.Code, created.Body.String())
	}
}

func TestChannelSecretUpdateMergesCallbackKeys(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	created := doJSON(t, srv, adminCookie, "POST", "/api/v1/channels", map[string]any{
		"name": "wecom-app", "type": "wecom_app",
		"corp_id": "corp", "agent_id": "1000001", "secret": "app-secret-xxxx",
		"token": "cb-token", "encoding_aes_key": "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create got %d body %s", created.Code, created.Body.String())
	}
	var ch struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &ch); err != nil {
		t.Fatal(err)
	}

	updated := doJSON(t, srv, adminCookie, "PUT", "/api/v1/channels/"+ch.ID, map[string]any{
		"secret": "rotated-secret-xxxx",
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("partial update got %d body %s", updated.Code, updated.Body.String())
	}

	var stored []byte
	if err := srv.DB.QueryRow(context.Background(), `select secret_ciphertext from notification_channels where id = $1`, ch.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	plain, err := crypto.Decrypt([]byte("0123456789abcdef0123456789abcdef"), stored)
	if err != nil {
		t.Fatal(err)
	}
	var secret map[string]string
	if err := json.Unmarshal([]byte(plain), &secret); err != nil {
		t.Fatal(err)
	}
	if secret["secret"] != "rotated-secret-xxxx" {
		t.Fatalf("secret = %q, want rotated", secret["secret"])
	}
	if secret["token"] != "cb-token" {
		t.Fatalf("token dropped on partial update: %+v", secret)
	}
	if secret["encoding_aes_key"] != "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG" {
		t.Fatalf("encoding_aes_key dropped on partial update: %+v", secret)
	}
	if secret["corp_id"] != "corp" || secret["agent_id"] != "1000001" {
		t.Fatalf("corp/agent dropped on partial update: %+v", secret)
	}
}

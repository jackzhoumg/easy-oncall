package notify_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/feishu"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
)

func TestFourChannelsImplementInterface(t *testing.T) {
	var _ notify.Channel = (*wecom.Bot)(nil)
	var _ notify.Channel = (*wecom.App)(nil)
	var _ notify.Channel = (*feishu.Bot)(nil)
	var _ notify.Channel = (*feishu.App)(nil)
}

func TestWeComBotSendMentionsUser(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("json: %v", err)
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	ch := wecom.NewBot(srv.URL, srv.Client())
	err := ch.Send(context.Background(), notify.Message{
		IncidentID:  "inc-1",
		Title:       "checkout down",
		Severity:    "P1",
		Status:      "Triggered",
		WeComUserID: "zhangsan",
		Phone:       "13800000000",
		DisplayName: "张三",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	text := string(raw)
	if !strings.Contains(text, "zhangsan") && !strings.Contains(text, "13800000000") {
		t.Fatalf("wecom bot payload missing mention: %s", text)
	}
	if !strings.Contains(text, "checkout down") {
		t.Fatalf("wecom bot payload missing title: %s", text)
	}
	if !strings.Contains(text, "张三") {
		t.Fatalf("wecom bot payload missing on-call name: %s", text)
	}
}

func TestWeComBotSendIncludesIncidentURL(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	ch := wecom.NewBot(srv.URL, srv.Client())
	err := ch.Send(context.Background(), notify.Message{
		IncidentID:  "inc-1",
		Title:       "checkout down",
		Severity:    "P1",
		Status:      "Triggered",
		DisplayName: "张三",
		URL:         "https://oncall.example/incidents/inc-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "https://oncall.example/incidents/inc-1") {
		t.Fatalf("wecom bot payload missing incident url: %s", got)
	}
}

func TestWeComBotSendUnboundUserStillMentionsPhone(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	ch := wecom.NewBot(srv.URL, srv.Client())
	err := ch.Send(context.Background(), notify.Message{
		Title:       "disk full",
		Phone:       "13900000000",
		DisplayName: "李四",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "13900000000") && !strings.Contains(got, "李四") {
		t.Fatalf("unbound user should still be mentioned, payload %s", got)
	}
}

func TestFeishuBotSendUnboundUserMentionsPhone(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	t.Cleanup(srv.Close)

	ch := feishu.NewBot(srv.URL, "", srv.Client())
	err := ch.Send(context.Background(), notify.Message{
		Title:       "disk full",
		Phone:       "13900000000",
		DisplayName: "李四",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "13900000000") || (!strings.Contains(got, "<at ") && !strings.Contains(got, `\u003cat `)) {
		t.Fatalf("unbound feishu user with phone must be @-mentioned, payload %s", got)
	}
	if strings.Contains(got, `"text":"@李四`) {
		t.Fatalf("plain @display-name is not a Feishu mention: %s", got)
	}
}

func TestFeishuBotSendMentionsOpenID(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	t.Cleanup(srv.Close)

	ch := feishu.NewBot(srv.URL, "", srv.Client())
	err := ch.Send(context.Background(), notify.Message{
		Title:        "api 5xx",
		FeishuOpenID: "ou_abc",
		DisplayName:  "王五",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "ou_abc") {
		t.Fatalf("feishu bot payload missing open_id: %s", got)
	}
}

func TestWeComAppSendUsesAccessTokenAndReturnsMessageID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("corpid") != "corp" || r.URL.Query().Get("corpsecret") != "app-secret" {
			t.Errorf("unexpected token query %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	mux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("access_token") != "tok" {
			t.Errorf("missing access_token")
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "zhangsan") {
			t.Errorf("app send missing userid: %s", body)
		}
		if !strings.Contains(string(body), "认领") {
			t.Errorf("app card missing ack button: %s", body)
		}
		if !strings.Contains(string(body), "inc-9_zhangsan") {
			t.Errorf("task_id must include incident and userid, body %s", body)
		}
		if strings.Contains(string(body), `"task_id":"inc-9"`) {
			t.Errorf("task_id must not be incident id alone: %s", body)
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","msgid":"msg-1"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ch := wecom.NewApp(wecom.AppConfig{
		CorpID:  "corp",
		AgentID: "1000001",
		Secret:  "app-secret",
		APIBase: srv.URL,
		Client:  srv.Client(),
	})
	msg := notify.Message{
		IncidentID:  "inc-9",
		Title:       "checkout down",
		Severity:    "P1",
		Status:      "Triggered",
		Version:     1,
		WeComUserID: "zhangsan",
	}
	if err := ch.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if ch.LastExternalID() != "msg-1" {
		t.Fatalf("external id %s", ch.LastExternalID())
	}
}

func TestFeishuAppSendPrivateCard(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-xxx","expire":7200}`))
	})
	mux.HandleFunc("/open-apis/im/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer t-xxx" {
			t.Errorf("auth %s", got)
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "ou_abc") {
			t.Errorf("missing open_id: %s", body)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_1"}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ch := feishu.NewApp(feishu.AppConfig{
		AppID:     "cli_xxx",
		AppSecret: "app-secret",
		APIBase:   srv.URL,
		Client:    srv.Client(),
	})
	if err := ch.Send(context.Background(), notify.Message{
		IncidentID:   "inc-2",
		Title:        "db down",
		Status:       "Triggered",
		Version:      1,
		FeishuOpenID: "ou_abc",
	}); err != nil {
		t.Fatal(err)
	}
	if ch.LastExternalID() != "om_1" {
		t.Fatalf("external id %s", ch.LastExternalID())
	}
}

func TestWeComAppUpdatePatchesCard(t *testing.T) {
	var updated bool
	var gotBody string
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	mux.HandleFunc("/cgi-bin/message/update_template_card", func(w http.ResponseWriter, r *http.Request) {
		updated = true
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		if !strings.Contains(string(body), "Acknowledged") && !strings.Contains(string(body), "已认领") {
			t.Errorf("update missing status: %s", body)
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ch := wecom.NewApp(wecom.AppConfig{
		CorpID: "corp", AgentID: "1000001", Secret: "s", APIBase: srv.URL, Client: srv.Client(),
	})
	if err := ch.Update(context.Background(), notify.Message{
		IncidentID: "inc-9", Title: "checkout down", Status: "Acknowledged",
		WeComUserID: "zhangsan", ExternalID: "msg-1", ResponseCode: "callback-resp-1",
	}); err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Fatal("expected template card update")
	}
	if !strings.Contains(gotBody, `"response_code":"callback-resp-1"`) {
		t.Fatalf("update must use callback response_code, payload %s", gotBody)
	}
	if strings.Contains(gotBody, `"response_code":"msg-1"`) {
		t.Fatalf("msgid must not be sent as response_code, payload %s", gotBody)
	}
}

func TestWeComAppUpdateSendsReplacementCardWithoutResponseCode(t *testing.T) {
	var updated, sent bool
	var sendBody string
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok","expires_in":7200}`))
	})
	mux.HandleFunc("/cgi-bin/message/update_template_card", func(w http.ResponseWriter, r *http.Request) {
		updated = true
		body, _ := io.ReadAll(r.Body)
		t.Errorf("must not call update_template_card without response_code: %s", body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	})
	mux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		sent = true
		body, _ := io.ReadAll(r.Body)
		sendBody = string(body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","msgid":"msg-replace"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ch := wecom.NewApp(wecom.AppConfig{
		CorpID: "corp", AgentID: "1000001", Secret: "s", APIBase: srv.URL, Client: srv.Client(),
	})
	if err := ch.Update(context.Background(), notify.Message{
		IncidentID: "inc-9", Title: "checkout down", Status: "Acknowledged",
		WeComUserID: "zhangsan", ExternalID: "msg-1", Version: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if updated {
		t.Fatal("msgid must not be used as response_code")
	}
	if !sent {
		t.Fatal("missing response_code must still update recipient with a replacement card")
	}
	if !strings.Contains(sendBody, "zhangsan") {
		t.Fatalf("replacement card missing userid: %s", sendBody)
	}
	if strings.Contains(sendBody, `"response_code":"msg-1"`) {
		t.Fatalf("msgid must not be sent as response_code: %s", sendBody)
	}
}

func TestFeishuAppUpdatePatchesCard(t *testing.T) {
	var patched bool
	mux := http.NewServeMux()
	mux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-xxx","expire":7200}`))
	})
	mux.HandleFunc("/open-apis/im/v1/messages/om_1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("method %s", r.Method)
		}
		patched = true
		_, _ = w.Write([]byte(`{"code":0}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ch := feishu.NewApp(feishu.AppConfig{
		AppID: "cli_xxx", AppSecret: "s", APIBase: srv.URL, Client: srv.Client(),
	})
	if err := ch.Update(context.Background(), notify.Message{
		IncidentID: "inc-2", Title: "db down", Status: "Resolved",
		FeishuOpenID: "ou_abc", ExternalID: "om_1",
	}); err != nil {
		t.Fatal(err)
	}
	if !patched {
		t.Fatal("expected feishu card patch")
	}
}

func TestWeComBotUpdateSendsStatusFollowUp(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	ch := wecom.NewBot(srv.URL, srv.Client())
	if err := ch.Update(context.Background(), notify.Message{
		Title: "checkout down", Status: "Acknowledged", DisplayName: "张三",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Acknowledged") && !strings.Contains(got, "已认领") {
		t.Fatalf("group follow-up missing status: %s", got)
	}
}

func TestHTTPClientUsesExplicitTimeout(t *testing.T) {
	client := notify.HTTPClient(nil)
	if client == http.DefaultClient {
		t.Fatal("notify HTTP client must not use DefaultClient")
	}
	if client.Timeout != notify.DefaultHTTPTimeout {
		t.Fatalf("timeout = %s, want %s", client.Timeout, notify.DefaultHTTPTimeout)
	}
}

func TestChannelSendFailureReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":40001,"errmsg":"invalid"}`))
	}))
	t.Cleanup(srv.Close)
	ch := wecom.NewBot(srv.URL, srv.Client())
	if err := ch.Send(context.Background(), notify.Message{Title: "x"}); err == nil {
		t.Fatal("expected send error")
	}
}

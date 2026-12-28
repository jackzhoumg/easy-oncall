package wecom

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppParseCallbackRejectsBadSignature(t *testing.T) {
	app := NewApp(AppConfig{
		CorpID: "corp", AgentID: "1", Secret: "s",
		Token: "cb-token", EncodingAESKey: "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature=bad&timestamp=1&nonce=n", bytes.NewReader([]byte(`<xml></xml>`)))
	if _, err := app.ParseCallback(req); err == nil {
		t.Fatal("expected signature failure")
	}
}

func TestAppParseCallbackMapsAck(t *testing.T) {
	app := NewApp(AppConfig{
		CorpID: "corp", AgentID: "1", Secret: "s",
		Token: "cb-token", EncodingAESKey: "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	plain := `<xml>
<ToUserName><![CDATA[corp]]></ToUserName>
<FromUserName><![CDATA[zhangsan]]></FromUserName>
<MsgType><![CDATA[event]]></MsgType>
<Event><![CDATA[template_card_event]]></Event>
<EventKey><![CDATA[ack|inc-1|3]]></EventKey>
<TaskId><![CDATA[inc-1_v3]]></TaskId>
<ResponseCode><![CDATA[callback-resp-1]]></ResponseCode>
</xml>`
	encrypt, err := EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	action, err := app.ParseCallback(req)
	if err != nil {
		t.Fatal(err)
	}
	if action.Type != "ack" || action.IncidentID != "inc-1" || action.IMUserID != "zhangsan" || action.Source != "wecom" || action.Version != 3 {
		t.Fatalf("action %+v", action)
	}
	if action.ResponseCode != "callback-resp-1" {
		t.Fatalf("response_code %q", action.ResponseCode)
	}
}

func TestAppParseCallbackResolvesIncidentFromEventKeyWithUserTaskID(t *testing.T) {
	app := NewApp(AppConfig{
		CorpID: "corp", AgentID: "1", Secret: "s",
		Token: "cb-token", EncodingAESKey: "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	plain := `<xml>
<FromUserName><![CDATA[zhangsan]]></FromUserName>
<MsgType><![CDATA[event]]></MsgType>
<Event><![CDATA[template_card_event]]></Event>
<EventKey><![CDATA[ack|inc-1|4]]></EventKey>
<TaskId><![CDATA[inc-1_zhangsan_v4]]></TaskId>
<ResponseCode><![CDATA[callback-resp-2]]></ResponseCode>
</xml>`
	encrypt, err := EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	action, err := app.ParseCallback(req)
	if err != nil {
		t.Fatal(err)
	}
	if action.Type != "ack" || action.IncidentID != "inc-1" || action.IMUserID != "zhangsan" || action.Version != 4 {
		t.Fatalf("action %+v", action)
	}
}

func TestAppParseCallbackResolvesIncidentFromCompositeTaskID(t *testing.T) {
	app := NewApp(AppConfig{
		CorpID: "corp", AgentID: "1", Secret: "s",
		Token: "cb-token", EncodingAESKey: "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
	})
	plain := `<xml>
<FromUserName><![CDATA[lisi]]></FromUserName>
<MsgType><![CDATA[event]]></MsgType>
<Event><![CDATA[template_card_event]]></Event>
<EventKey><![CDATA[resolve|inc-9|2]]></EventKey>
<TaskId><![CDATA[inc-9_lisi_v2]]></TaskId>
</xml>`
	encrypt, err := EncryptWeCom("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	timestamp, nonce := "1400000000", "nonce1"
	sig := SignWeCom("cb-token", timestamp, nonce, encrypt)
	body := "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt></xml>"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/wecom?msg_signature="+sig+"&timestamp="+timestamp+"&nonce="+nonce, bytes.NewReader([]byte(body)))
	action, err := app.ParseCallback(req)
	if err != nil {
		t.Fatal(err)
	}
	if action.Type != "resolve" || action.IncidentID != "inc-9" || action.Version != 2 {
		t.Fatalf("composite task_id must still resolve incident, action %+v", action)
	}
}

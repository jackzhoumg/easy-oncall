package feishu

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

func TestAppParseCallbackRejectsEmptyConfiguredToken(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s"})
	body, _ := json.Marshal(map[string]any{
		"token":     "anything",
		"type":      "url_verification",
		"challenge": "abc",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	if _, err := app.ParseCallback(req); err == nil {
		t.Fatal("empty verification_token must reject callback")
	}
}

func TestAppParseCallbackRejectsEmptyIncomingToken(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me"})
	body, _ := json.Marshal(map[string]any{
		"type":      "url_verification",
		"challenge": "abc",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	if _, err := app.ParseCallback(req); err == nil {
		t.Fatal("missing callback token must be rejected")
	}
}

func TestAppParseCallbackRequiresSignatureWhenEncryptKeySet(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me", EncryptKey: "enc-key"})
	plain, _ := json.Marshal(map[string]any{
		"token":     "verify-me",
		"type":      "url_verification",
		"challenge": "abc",
	})
	enc, err := encryptFeishuForTest("enc-key", string(plain))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"encrypt": enc})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	if _, err := app.ParseCallback(req); err == nil {
		t.Fatal("encrypt_key requires Feishu signature headers")
	}
}

func TestAppParseCallbackAcceptsValidSignatureWhenEncryptKeySet(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me", EncryptKey: "enc-key"})
	plain, _ := json.Marshal(map[string]any{
		"token":     "verify-me",
		"type":      "url_verification",
		"challenge": "abc",
	})
	enc, err := encryptFeishuForTest("enc-key", string(plain))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"encrypt": enc})
	timestamp, nonce := "1710000000", "nonce-1"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	req.Header.Set("X-Lark-Request-Timestamp", timestamp)
	req.Header.Set("X-Lark-Request-Nonce", nonce)
	req.Header.Set("X-Lark-Signature", feishuSignature(timestamp, nonce, "enc-key", body))
	action, err := app.ParseCallback(req)
	if err != nil {
		t.Fatal(err)
	}
	if action.Challenge != "abc" {
		t.Fatalf("challenge %s", action.Challenge)
	}
}

func TestAppParseCallbackRejectsBadSignatureWhenEncryptKeySet(t *testing.T) {
	app := NewApp(AppConfig{AppID: "cli", AppSecret: "s", VerificationToken: "verify-me", EncryptKey: "enc-key"})
	plain, _ := json.Marshal(map[string]any{
		"token":     "verify-me",
		"type":      "url_verification",
		"challenge": "abc",
	})
	enc, err := encryptFeishuForTest("enc-key", string(plain))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"encrypt": enc})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/feishu", bytes.NewReader(body))
	req.Header.Set("X-Lark-Request-Timestamp", "1710000000")
	req.Header.Set("X-Lark-Request-Nonce", "nonce-1")
	req.Header.Set("X-Lark-Signature", "deadbeef")
	if _, err := app.ParseCallback(req); err == nil {
		t.Fatal("bad Feishu signature must be rejected")
	}
}

func feishuSignature(timestamp, nonce, encryptKey string, body []byte) string {
	sum := sha256.Sum256([]byte(timestamp + nonce + encryptKey + string(body)))
	return hex.EncodeToString(sum[:])
}

func encryptFeishuForTest(encryptKey, plain string) (string, error) {
	sum := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return "", err
	}
	padded := pkcs7PadForTest([]byte(plain), aes.BlockSize)
	iv := bytes.Repeat([]byte{1}, aes.BlockSize)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(append(iv, out...)), nil
}

func pkcs7PadForTest(data []byte, block int) []byte {
	n := block - len(data)%block
	if n == 0 {
		n = block
	}
	out := make([]byte, len(data)+n)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(n)
	}
	return out
}

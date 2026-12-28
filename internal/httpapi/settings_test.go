package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

func TestCallbackSettingsRequiresAuth(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", "GET", "/api/v1/settings/callback", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated callback settings got %d body %s, want 401", res.Code, res.Body.String())
	}
}

func TestMemberCannotReadCallbackSettings(t *testing.T) {
	srv := newTestServer(t)
	memberCookie := login(t, srv, "member", "member-pass")
	res := doJSON(t, srv, memberCookie, "GET", "/api/v1/settings/callback", nil)
	if res.Code != http.StatusForbidden {
		t.Fatalf("member callback settings got %d body %s, want 403", res.Code, res.Body.String())
	}
}

func TestAdminCallbackSettingsReturnsPlatformTokenAndPaths(t *testing.T) {
	srv := newTestServer(t)
	adminCookie := login(t, srv, "admin", "admin-pass")
	res := doJSON(t, srv, adminCookie, "GET", "/api/v1/settings/callback", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("admin callback settings got %d body %s, want 200", res.Code, res.Body.String())
	}

	var body struct {
		PlatformToken      string `json:"platform_token"`
		WeComCallbackPath  string `json:"wecom_callback_path"`
		FeishuCallbackPath string `json:"feishu_callback_path"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	wantToken := notify.PlatformCallbackToken("0123456789abcdef0123456789abcdef")
	if body.PlatformToken != wantToken {
		t.Fatalf("platform_token = %q, want derived token", body.PlatformToken)
	}
	wantWeCom := "/api/v1/callbacks/wecom?platform_token=" + wantToken
	wantFeishu := "/api/v1/callbacks/feishu?platform_token=" + wantToken
	if body.WeComCallbackPath != wantWeCom {
		t.Fatalf("wecom_callback_path = %q, want %q", body.WeComCallbackPath, wantWeCom)
	}
	if body.FeishuCallbackPath != wantFeishu {
		t.Fatalf("feishu_callback_path = %q, want %q", body.FeishuCallbackPath, wantFeishu)
	}
	raw := res.Body.String()
	if strings.Contains(raw, "0123456789abcdef0123456789abcdef") {
		t.Fatalf("callback settings leaked master key: %s", raw)
	}
}

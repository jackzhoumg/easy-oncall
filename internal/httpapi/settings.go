package httpapi

import (
	"net/http"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

type callbackSettingsResponse struct {
	PlatformToken      string `json:"platform_token"`
	WeComCallbackPath  string `json:"wecom_callback_path"`
	FeishuCallbackPath string `json:"feishu_callback_path"`
}

func (s *Server) handleCallbackSettings(w http.ResponseWriter, _ *http.Request) {
	token := notify.PlatformCallbackToken(s.cfg.MasterKey)
	writeJSON(w, http.StatusOK, callbackSettingsResponse{
		PlatformToken:      token,
		WeComCallbackPath:  "/api/v1/callbacks/wecom?platform_token=" + token,
		FeishuCallbackPath: "/api/v1/callbacks/feishu?platform_token=" + token,
	})
}

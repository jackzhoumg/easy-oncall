package httpapi

import (
	"net/http"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

// callbackSettingsResponse 返回管理员需要填到 IM 后台的回调路径和平台令牌。
type callbackSettingsResponse struct {
	PlatformToken      string `json:"platform_token"`
	WeComCallbackPath  string `json:"wecom_callback_path"`
	FeishuCallbackPath string `json:"feishu_callback_path"`
}

// handleCallbackSettings 把带 platform_token 的回调路径返回给管理员，方便填到企业微信/飞书后台。
func (s *Server) handleCallbackSettings(w http.ResponseWriter, _ *http.Request) {
	token := notify.PlatformCallbackToken(s.cfg.MasterKey)
	writeJSON(w, http.StatusOK, callbackSettingsResponse{
		PlatformToken:      token,
		WeComCallbackPath:  "/api/v1/callbacks/wecom?platform_token=" + token,
		FeishuCallbackPath: "/api/v1/callbacks/feishu?platform_token=" + token,
	})
}

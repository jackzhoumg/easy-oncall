package notify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// PlatformCallbackToken 用主密钥对固定字符串做 HMAC-SHA256，得到平台回调令牌。
// HMAC 能证明“这个 token 是持有 MasterKey 的服务算出来的”，IM 回调 URL 带上它，可挡住随便伪造的请求。
func PlatformCallbackToken(masterKey string) string {
	mac := hmac.New(sha256.New, []byte(masterKey))
	_, _ = mac.Write([]byte("easy-oncall-callback"))
	return hex.EncodeToString(mac.Sum(nil))
}

// ValidPlatformCallbackToken 用 hmac.Equal 做恒定时间比较，避免通过响应耗时猜测 token。
func ValidPlatformCallbackToken(masterKey, got string) bool {
	want := PlatformCallbackToken(masterKey)
	if got == "" || want == "" {
		return false
	}
	return hmac.Equal([]byte(got), []byte(want))
}

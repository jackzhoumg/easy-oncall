package notify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

func PlatformCallbackToken(masterKey string) string {
	mac := hmac.New(sha256.New, []byte(masterKey))
	_, _ = mac.Write([]byte("easy-oncall-callback"))
	return hex.EncodeToString(mac.Sum(nil))
}

func ValidPlatformCallbackToken(masterKey, got string) bool {
	want := PlatformCallbackToken(masterKey)
	if got == "" || want == "" {
		return false
	}
	return hmac.Equal([]byte(got), []byte(want))
}

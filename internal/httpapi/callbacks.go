package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// wecomReplyCtxKey 把企业微信加密回复所需的 token / AES key 放进 request context。
type wecomReplyCtxKey struct{}

// wecomReplyConfig 是回给企业微信的加密 XML 所需材料。
type wecomReplyConfig struct {
	Token          string
	EncodingAESKey string
	CorpID         string
	Timestamp      string
	Nonce          string
}

// handleWeComCallback 处理企业微信应用回调，包括 URL 校验 GET 和按钮事件 POST。
func (s *Server) handleWeComCallback(w http.ResponseWriter, r *http.Request) {
	s.handleIMCallback(w, r, "wecom_app", "wecom")
}

// handleFeishuCallback 处理飞书应用回调，包括 url_verification 和卡片按钮事件。
func (s *Server) handleFeishuCallback(w http.ResponseWriter, r *http.Request) {
	s.handleIMCallback(w, r, "feishu_app", "feishu")
}

// handleIMCallback 处理企业微信/飞书回调。
// 先校验平台 HMAC 令牌，再遍历已启用的同类型渠道尝试解析；任一渠道验签成功即可。
// URL 校验（echo / challenge）直接回给 IM 平台；真正的卡片操作再映射到故障状态机。
func (s *Server) handleIMCallback(w http.ResponseWriter, r *http.Request, channelType, source string) {
	// 第一道鉴权：平台 HMAC 令牌。没有它，任何人都能往回调 URL 打请求。
	if !s.validPlatformCallback(r) {
		writeError(w, http.StatusUnauthorized, "invalid_signature")
		return
	}
	if s.sender == nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_callback")
		return
	}
	if len(body) > maxRequestBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
		return
	}
	rows, err := s.queries.ListEnabledNotificationChannelsByType(r.Context(), channelType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, "invalid_signature")
		return
	}
	// 同一类型可能配置了多个应用渠道。逐个尝试验签解密，任一成功即可。
	var action notify.Action
	var parsed bool
	var matched sqlc.NotificationChannel
	var lastErr error
	for _, row := range rows {
		channel, err := s.sender.OpenChannel(row)
		if err != nil {
			lastErr = err
			continue
		}
		req := r.Clone(r.Context())
		req.Body = io.NopCloser(bytesReader(body))
		got, err := channel.ParseCallback(req)
		if err != nil {
			lastErr = err
			continue
		}
		action = got
		matched = row
		parsed = true
		break
	}
	if !parsed {
		_ = lastErr
		writeError(w, http.StatusUnauthorized, "invalid_signature")
		return
	}
	if source == "wecom" {
		if cfg, ok := s.wecomReplyFromChannel(matched, r); ok {
			r = r.WithContext(context.WithValue(r.Context(), wecomReplyCtxKey{}, cfg))
		}
	}
	// URL 校验：企业微信回 echo 明文，飞书回 challenge。这时还没有卡片操作。
	if action.Echo != "" {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(action.Echo))
		return
	}
	if action.Challenge != "" {
		writeJSON(w, http.StatusOK, map[string]string{"challenge": action.Challenge})
		return
	}
	if action.IncidentID == "" || action.Type == "" {
		s.writeIMCallbackResult(w, r, source, false, "无效的卡片操作")
		return
	}

	// 把 IM 用户映射到本系统用户。未绑定则拒绝操作，避免匿名改故障状态。
	user, err := s.lookupIMUser(r, source, action.IMUserID)
	if err != nil {
		s.writeIMCallbackResult(w, r, source, false, "请先绑定 IM 账号")
		return
	}
	if source == "wecom" && action.ResponseCode != "" {
		if incID, parseErr := parseUUID(action.IncidentID); parseErr == nil {
			_ = s.queries.SetWeComDeliveryResponseCode(r.Context(), sqlc.SetWeComDeliveryResponseCodeParams{
				ResponseCode: optionalText(action.ResponseCode),
				IncidentID:   incID,
				UserID:       user.ID,
			})
		}
	}

	version := action.Version
	if version <= 0 {
		s.writeIMCallbackResult(w, r, source, false, "无效的卡片操作")
		return
	}
	duration := action.DurationMinutes
	if action.Type == "snooze" && duration <= 0 {
		duration = 30
	}
	// 卡片操作走与 UI 相同的状态机和乐观锁。
	s.applyIncidentAction(w, r, action.IncidentID, action.Type, source, user, incidentActionRequest{
		Version:         version,
		DurationMinutes: duration,
	})
}

// validPlatformCallback 检查 query 或 header 中的平台令牌，挡住未配置回调地址的伪造请求。
func (s *Server) validPlatformCallback(r *http.Request) bool {
	got := r.URL.Query().Get("platform_token")
	if got == "" {
		got = r.Header.Get("X-EasyOncall-Callback-Token")
	}
	return notify.ValidPlatformCallbackToken(s.cfg.MasterKey, got)
}

// wecomReplyFromChannel 解密匹配到的企业微信渠道密钥，供稍后加密回调响应。
func (s *Server) wecomReplyFromChannel(row sqlc.NotificationChannel, r *http.Request) (wecomReplyConfig, bool) {
	plain, err := crypto.Decrypt([]byte(s.cfg.MasterKey), row.SecretCiphertext)
	if err != nil {
		return wecomReplyConfig{}, false
	}
	secret := map[string]string{}
	if err := json.Unmarshal([]byte(plain), &secret); err != nil {
		return wecomReplyConfig{}, false
	}
	return wecomReplyConfig{
		Token:          secret["token"],
		EncodingAESKey: secret["encoding_aes_key"],
		CorpID:         secret["corp_id"],
		Timestamp:      r.URL.Query().Get("timestamp"),
		Nonce:          r.URL.Query().Get("nonce"),
	}, true
}

// writeIMCallbackResult 按平台格式回写操作结果。飞书用 toast JSON；企业微信尽量回加密 XML，失败则回纯文本。
func (s *Server) writeIMCallbackResult(w http.ResponseWriter, r *http.Request, source string, ok bool, message string) {
	if source == "feishu" {
		toastType := "success"
		if !ok {
			toastType = "error"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"toast": map[string]string{"type": toastType, "content": message},
		})
		return
	}
	if source == "wecom" {
		plain := "<xml><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[" + message + "]]></Content></xml>"
		if cfg, found := r.Context().Value(wecomReplyCtxKey{}).(wecomReplyConfig); found && cfg.EncodingAESKey != "" {
			if enc, err := wecom.EncryptReply(cfg.EncodingAESKey, cfg.CorpID, cfg.Token, cfg.Timestamp, cfg.Nonce, plain); err == nil {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(enc))
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(message))
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_callback")
}

// lookupIMUser 用企业微信 userid 或飞书 open_id 查找已绑定的系统用户。
func (s *Server) lookupIMUser(r *http.Request, source, imUserID string) (sqlc.User, error) {
	if imUserID == "" {
		return sqlc.User{}, errors.New("missing im user")
	}
	switch source {
	case "wecom":
		return s.queries.GetUserByWecomUserID(r.Context(), optionalText(imUserID))
	case "feishu":
		return s.queries.GetUserByFeishuOpenID(r.Context(), optionalText(imUserID))
	default:
		return sqlc.User{}, errors.New("unknown source")
	}
}

// bytesReader 把已读出的回调 body 重新包成 ReadCloser，以便对每个渠道各解析一次。
func bytesReader(b []byte) *readCloser {
	return &readCloser{b: b}
}

// readCloser 是内存中的只读 body，实现 io.ReadCloser。
type readCloser struct {
	b []byte
	i int
}

// Read 从内存缓冲读取，读完返回 io.EOF。
func (r *readCloser) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}

// Close 无底层资源需要释放。
func (r *readCloser) Close() error { return nil }

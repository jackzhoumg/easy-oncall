package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type wecomReplyCtxKey struct{}

type wecomReplyConfig struct {
	Token          string
	EncodingAESKey string
	CorpID         string
	Timestamp      string
	Nonce          string
}

func (s *Server) handleWeComCallback(w http.ResponseWriter, r *http.Request) {
	s.handleIMCallback(w, r, "wecom_app", "wecom")
}

func (s *Server) handleFeishuCallback(w http.ResponseWriter, r *http.Request) {
	s.handleIMCallback(w, r, "feishu_app", "feishu")
}

func (s *Server) handleIMCallback(w http.ResponseWriter, r *http.Request, channelType, source string) {
	if !s.validPlatformCallback(r) {
		writeError(w, http.StatusUnauthorized, "invalid_signature")
		return
	}
	if s.sender == nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_callback")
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
		id, parseErr := parseUUID(action.IncidentID)
		if parseErr != nil {
			s.writeIMCallbackResult(w, r, source, false, "无效的卡片操作")
			return
		}
		inc, getErr := s.queries.GetIncident(r.Context(), id)
		if getErr != nil {
			if errors.Is(getErr, pgx.ErrNoRows) {
				s.writeIMCallbackResult(w, r, source, false, "故障不存在")
				return
			}
			s.writeIMCallbackResult(w, r, source, false, "操作失败")
			return
		}
		version = int(inc.Version)
	}
	duration := action.DurationMinutes
	if action.Type == "snooze" && duration <= 0 {
		duration = 30
	}
	s.applyIncidentAction(w, r, action.IncidentID, action.Type, source, user, incidentActionRequest{
		Version:         version,
		DurationMinutes: duration,
	})
}

func (s *Server) validPlatformCallback(r *http.Request) bool {
	got := r.URL.Query().Get("platform_token")
	if got == "" {
		got = r.Header.Get("X-EasyOncall-Callback-Token")
	}
	return notify.ValidPlatformCallbackToken(s.cfg.MasterKey, got)
}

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

func bytesReader(b []byte) *readCloser {
	return &readCloser{b: b}
}

type readCloser struct {
	b []byte
	i int
}

func (r *readCloser) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}

func (r *readCloser) Close() error { return nil }

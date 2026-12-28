package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type channelRequest struct {
	Name              string `json:"name"`
	Type              string `json:"type"`
	Enabled           *bool  `json:"enabled"`
	WebhookURL        string `json:"webhook_url"`
	Secret            string `json:"secret"`
	CorpID            string `json:"corp_id"`
	AgentID           string `json:"agent_id"`
	Token             string `json:"token"`
	EncodingAESKey    string `json:"encoding_aes_key"`
	AppID             string `json:"app_id"`
	AppSecret         string `json:"app_secret"`
	VerificationToken string `json:"verification_token"`
	EncryptKey        string `json:"encrypt_key"`
}

type channelResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	SecretSuffix string `json:"secret_suffix"`
	Enabled      bool   `json:"enabled"`
}

func channelDetail(row sqlc.NotificationChannel) channelResponse {
	return channelResponse{
		ID:           formatUUID(row.ID),
		Name:         row.Name,
		Type:         row.Type,
		SecretSuffix: row.SecretSuffix,
		Enabled:      row.Enabled,
	}
}

func validChannelType(t string) bool {
	switch t {
	case "wecom_bot", "wecom_app", "feishu_bot", "feishu_app":
		return true
	default:
		return false
	}
}

func channelSecretMap(req channelRequest) (map[string]string, string, error) {
	secret := map[string]string{}
	primary := ""
	switch req.Type {
	case "wecom_bot", "feishu_bot":
		primary = strings.TrimSpace(req.WebhookURL)
		if primary == "" {
			primary = strings.TrimSpace(req.Secret)
		}
		if primary == "" {
			return nil, "", errors.New("missing webhook")
		}
		secret["webhook_url"] = primary
		if req.Type == "feishu_bot" && strings.TrimSpace(req.Secret) != "" && req.Secret != primary {
			secret["secret"] = strings.TrimSpace(req.Secret)
		}
	case "wecom_app":
		if strings.TrimSpace(req.CorpID) == "" || strings.TrimSpace(req.AgentID) == "" || strings.TrimSpace(req.Secret) == "" {
			return nil, "", errors.New("missing wecom app secret")
		}
		if strings.TrimSpace(req.Token) == "" || strings.TrimSpace(req.EncodingAESKey) == "" {
			return nil, "", errors.New("missing wecom callback secret")
		}
		secret["corp_id"] = strings.TrimSpace(req.CorpID)
		secret["agent_id"] = strings.TrimSpace(req.AgentID)
		secret["secret"] = strings.TrimSpace(req.Secret)
		secret["token"] = strings.TrimSpace(req.Token)
		secret["encoding_aes_key"] = strings.TrimSpace(req.EncodingAESKey)
		primary = secret["secret"]
	case "feishu_app":
		appSecret := strings.TrimSpace(req.AppSecret)
		if appSecret == "" {
			appSecret = strings.TrimSpace(req.Secret)
		}
		verificationToken := strings.TrimSpace(req.VerificationToken)
		if verificationToken == "" {
			verificationToken = strings.TrimSpace(req.Token)
		}
		if strings.TrimSpace(req.AppID) == "" || appSecret == "" || verificationToken == "" {
			return nil, "", errors.New("missing feishu app secret")
		}
		secret["app_id"] = strings.TrimSpace(req.AppID)
		secret["app_secret"] = appSecret
		secret["verification_token"] = verificationToken
		secret["encrypt_key"] = strings.TrimSpace(req.EncryptKey)
		primary = appSecret
	default:
		return nil, "", errors.New("invalid type")
	}
	return secret, primary, nil
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountNotificationChannels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListNotificationChannels(r.Context(), sqlc.ListNotificationChannelsParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]channelResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, channelDetail(row))
	}
	writeList(w, out, page, total)
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var req channelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Type = strings.TrimSpace(req.Type)
	if req.Name == "" || !validChannelType(req.Type) {
		writeError(w, http.StatusBadRequest, "invalid_channel")
		return
	}
	secret, primary, err := channelSecretMap(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_channel")
		return
	}
	raw, err := json.Marshal(secret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	ct, suffix, err := crypto.Encrypt([]byte(s.cfg.MasterKey), string(raw))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if suffix != crypto.Suffix(primary) {
		suffix = crypto.Suffix(primary)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	row, err := s.queries.CreateNotificationChannel(r.Context(), sqlc.CreateNotificationChannelParams{
		Name:             req.Name,
		Type:             req.Type,
		SecretCiphertext: ct,
		SecretSuffix:     suffix,
		Enabled:          enabled,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, channelDetail(row))
}

func (s *Server) handleGetChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	row, err := s.queries.GetNotificationChannel(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, channelDetail(row))
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	existing, err := s.queries.GetNotificationChannel(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	var req channelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = existing.Name
	}
	enabled := existing.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	ct := existing.SecretCiphertext
	suffix := existing.SecretSuffix
	if req.Type == "" {
		req.Type = existing.Type
	}
	if channelSecretTouched(req) {
		plain, err := crypto.Decrypt([]byte(s.cfg.MasterKey), existing.SecretCiphertext)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		existingSecret := map[string]string{}
		if err := json.Unmarshal([]byte(plain), &existingSecret); err != nil {
			existingSecret["secret"] = plain
		}
		merged := mergeChannelRequest(existing.Type, existingSecret, req)
		secret, primary, err := channelSecretMap(merged)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_channel")
			return
		}
		raw, err := json.Marshal(secret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		ct, _, err = crypto.Encrypt([]byte(s.cfg.MasterKey), string(raw))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		suffix = crypto.Suffix(primary)
	}
	row, err := s.queries.UpdateNotificationChannel(r.Context(), sqlc.UpdateNotificationChannelParams{
		ID:               id,
		Name:             name,
		SecretCiphertext: ct,
		SecretSuffix:     suffix,
		Enabled:          enabled,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, channelDetail(row))
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetNotificationChannel(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	n, err := s.queries.CountPoliciesByChannel(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	d, err := s.queries.CountDeliveriesByChannel(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if d > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if err := s.queries.DeleteNotificationChannel(r.Context(), id); err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetNotificationChannel(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if s.sender == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "notifier unavailable"})
		return
	}
	user, _ := currentUser(r)
	if err := s.sender.TestChannel(r.Context(), formatUUID(id), user); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func channelSecretTouched(req channelRequest) bool {
	return req.WebhookURL != "" || req.Secret != "" || req.AppSecret != "" || req.CorpID != "" || req.AgentID != "" || req.AppID != "" || req.VerificationToken != "" || req.EncryptKey != "" || req.Token != "" || req.EncodingAESKey != ""
}

func mergeChannelRequest(channelType string, existing map[string]string, req channelRequest) channelRequest {
	req.Type = channelType
	if strings.TrimSpace(req.WebhookURL) == "" {
		req.WebhookURL = existing["webhook_url"]
	}
	if strings.TrimSpace(req.Secret) == "" {
		req.Secret = firstNonEmpty(existing["secret"], existing["app_secret"])
	}
	if strings.TrimSpace(req.CorpID) == "" {
		req.CorpID = existing["corp_id"]
	}
	if strings.TrimSpace(req.AgentID) == "" {
		req.AgentID = existing["agent_id"]
	}
	if strings.TrimSpace(req.Token) == "" {
		req.Token = firstNonEmpty(existing["token"], existing["verification_token"])
	}
	if strings.TrimSpace(req.EncodingAESKey) == "" {
		req.EncodingAESKey = existing["encoding_aes_key"]
	}
	if strings.TrimSpace(req.AppID) == "" {
		req.AppID = existing["app_id"]
	}
	if strings.TrimSpace(req.AppSecret) == "" {
		req.AppSecret = firstNonEmpty(existing["app_secret"], existing["secret"])
	}
	if strings.TrimSpace(req.VerificationToken) == "" {
		req.VerificationToken = firstNonEmpty(existing["verification_token"], existing["token"])
	}
	if strings.TrimSpace(req.EncryptKey) == "" {
		req.EncryptKey = existing["encrypt_key"]
	}
	return req
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func parseOptionalChannelID(raw string) (pgtype.UUID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pgtype.UUID{}, nil
	}
	return parseUUID(raw)
}

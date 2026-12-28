package feishu

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

type Bot struct {
	WebhookURL string
	Secret     string
	Client     *http.Client
}

func NewBot(webhookURL, secret string, client *http.Client) *Bot {
	return &Bot{WebhookURL: webhookURL, Secret: secret, Client: notify.HTTPClient(client)}
}

func (b *Bot) Send(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botPayload(msg, false))
}

func (b *Bot) Update(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botPayload(msg, true))
}

func (b *Bot) ParseCallback(r *http.Request) (notify.Action, error) {
	return notify.Action{}, fmt.Errorf("feishu bot does not accept callbacks")
}

func botPayload(msg notify.Message, followUp bool) map[string]any {
	text := fmt.Sprintf("[%s] %s\n状态: %s", msg.Severity, msg.Title, notify.StatusLabel(msg.Status))
	if followUp || msg.Kind == "status" {
		text = fmt.Sprintf("故障状态变更: %s → %s", msg.Title, notify.StatusLabel(msg.Status))
	}
	if mention := feishuAtID(msg); mention != "" {
		name := msg.DisplayName
		if name == "" {
			name = mention
		}
		text = fmt.Sprintf("<at user_id=\"%s\">%s</at> %s", mention, name, text)
	}
	return map[string]any{
		"msg_type": "text",
		"content":  map[string]any{"text": text},
	}
}

func feishuAtID(msg notify.Message) string {
	if msg.FeishuOpenID != "" {
		return msg.FeishuOpenID
	}
	if msg.Phone != "" {
		return msg.Phone
	}
	return ""
}

func CanMention(msg notify.Message) bool {
	return feishuAtID(msg) != ""
}

func (b *Bot) post(ctx context.Context, payload map[string]any) error {
	if b.Secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		payload["timestamp"] = ts
		payload["sign"] = feishuBotSign(ts, b.Secret)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.WebhookURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		if resp.StatusCode >= 300 {
			return fmt.Errorf("feishu bot: %s", strings.TrimSpace(string(body)))
		}
		return nil
	}
	if out.Code != 0 {
		return fmt.Errorf("feishu bot: %d %s", out.Code, out.Msg)
	}
	return nil
}

func feishuBotSign(timestamp, secret string) string {
	stringToSign := timestamp + "\n" + secret
	mac := hmac.New(sha256.New, []byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

package wecom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

type Bot struct {
	WebhookURL string
	Client     *http.Client
}

func NewBot(webhookURL string, client *http.Client) *Bot {
	return &Bot{WebhookURL: webhookURL, Client: notify.HTTPClient(client)}
}

func (b *Bot) Send(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botText(msg, false))
}

func (b *Bot) Update(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botText(msg, true))
}

func (b *Bot) ParseCallback(r *http.Request) (notify.Action, error) {
	return notify.Action{}, fmt.Errorf("wecom bot does not accept callbacks")
}

func (b *Bot) post(ctx context.Context, payload map[string]any) error {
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
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("wecom bot: %s", strings.TrimSpace(string(body)))
	}
	if out.ErrCode != 0 {
		return fmt.Errorf("wecom bot: %d %s", out.ErrCode, out.ErrMsg)
	}
	return nil
}

func botText(msg notify.Message, followUp bool) map[string]any {
	content := fmt.Sprintf("[%s] %s\n状态: %s", msg.Severity, msg.Title, notify.StatusLabel(msg.Status))
	if followUp || msg.Kind == "status" {
		content = fmt.Sprintf("故障状态变更: %s → %s", msg.Title, notify.StatusLabel(msg.Status))
	}
	text := map[string]any{"content": content}
	if msg.WeComUserID != "" {
		text["mentioned_list"] = []string{msg.WeComUserID}
	} else if msg.Phone != "" {
		text["mentioned_mobile_list"] = []string{msg.Phone}
	} else if msg.DisplayName != "" {
		text["content"] = content + " @" + msg.DisplayName
	}
	return map[string]any{"msgtype": "text", "text": text}
}

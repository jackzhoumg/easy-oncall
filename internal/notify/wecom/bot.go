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

// Bot 是企业微信群机器人。只能往群里发文本，不能接收按钮回调。
type Bot struct {
	WebhookURL string
	Client     *http.Client
}

// NewBot 创建企业微信群机器人。client 为空时使用带超时的默认 HTTP 客户端。
func NewBot(webhookURL string, client *http.Client) *Bot {
	return &Bot{WebhookURL: webhookURL, Client: notify.HTTPClient(client)}
}

// Send 往群里发一条告警文本，并尽量 @ 到值班人。
func (b *Bot) Send(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botText(msg, false))
}

// Update 在故障状态变化后往群里再发一条跟进文本。群机器人不能改已发出的消息。
func (b *Bot) Update(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botText(msg, true))
}

// ParseCallback 群机器人不接收按钮回调，始终返回错误。
func (b *Bot) ParseCallback(r *http.Request) (notify.Action, error) {
	return notify.Action{}, fmt.Errorf("wecom bot does not accept callbacks")
}

// post 向 webhook POST JSON，并检查企业微信返回的 errcode。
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

// botBody 组装值班人能直接处理的群文本：级别、状态、值班人和故障链接。
func botBody(msg notify.Message, followUp bool) string {
	if msg.Kind == "test" {
		content := "Easy Oncall 测试通知\n这个群已经能收到值班呼叫。"
		if msg.DisplayName != "" {
			content += "\n测试人: " + msg.DisplayName
		}
		return content
	}
	if msg.Kind == "handoff" {
		return msg.Title
	}
	content := fmt.Sprintf("[%s] %s\n状态: %s", msg.Severity, msg.Title, notify.StatusLabel(msg.Status))
	if followUp || msg.Kind == "status" {
		content = fmt.Sprintf("故障状态变更: %s → %s", msg.Title, notify.StatusLabel(msg.Status))
	}
	if msg.DisplayName != "" {
		content += "\n值班: " + msg.DisplayName
	}
	if msg.URL != "" {
		content += "\n处理: " + msg.URL
	}
	return content
}

// botText 组装群消息。优先 @ 企业微信 userid，其次手机号，都没有则在文本末尾写显示名。
func botText(msg notify.Message, followUp bool) map[string]any {
	content := botBody(msg, followUp)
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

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

// Bot 是飞书自定义机器人。Secret 非空时按飞书文档对 timestamp+secret 做 HMAC-SHA256 签名。
type Bot struct {
	WebhookURL string
	Secret     string
	Client     *http.Client
}

// NewBot 创建飞书自定义机器人。Secret 非空时发送前会做 HMAC-SHA256 签名。
func NewBot(webhookURL, secret string, client *http.Client) *Bot {
	return &Bot{WebhookURL: webhookURL, Secret: secret, Client: notify.HTTPClient(client)}
}

// Send 往飞书群发一条告警文本，并尽量 @ 到值班人。
func (b *Bot) Send(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botPayload(msg, false))
}

// Update 在故障状态变化后往群里再发一条跟进文本。自定义机器人不能改已发出的消息。
func (b *Bot) Update(ctx context.Context, msg notify.Message) error {
	return b.post(ctx, botPayload(msg, true))
}

// ParseCallback 飞书自定义机器人不接收按钮回调，始终返回错误。
func (b *Bot) ParseCallback(r *http.Request) (notify.Action, error) {
	return notify.Action{}, fmt.Errorf("feishu bot does not accept callbacks")
}

// botPayload 组装飞书群文本。有 open_id 或手机号时在文本前加 <at>。
func botPayload(msg notify.Message, followUp bool) map[string]any {
	text := fmt.Sprintf("[%s] %s\n状态: %s", msg.Severity, msg.Title, notify.StatusLabel(msg.Status))
	if msg.Kind == "test" {
		text = "Easy Oncall 测试通知\n这个群已经能收到值班呼叫。"
	} else if msg.Kind == "handoff" {
		text = msg.Title
	} else if followUp || msg.Kind == "status" {
		text = fmt.Sprintf("故障状态变更: %s → %s", msg.Title, notify.StatusLabel(msg.Status))
	}
	if msg.Kind != "test" && msg.DisplayName != "" {
		text += "\n值班: " + msg.DisplayName
	}
	if msg.Kind != "test" && msg.URL != "" {
		text += "\n处理: " + msg.URL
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

// feishuAtID 优先用 open_id @ 人，没有则退回手机号。
func feishuAtID(msg notify.Message) string {
	if msg.FeishuOpenID != "" {
		return msg.FeishuOpenID
	}
	if msg.Phone != "" {
		return msg.Phone
	}
	return ""
}

// CanMention 判断能否在飞书群里 @ 到人。没有 open_id 也没有手机号时，发送层会记 mention_failed。
func CanMention(msg notify.Message) bool {
	return feishuAtID(msg) != ""
}

// post 向飞书 webhook POST。配置了 Secret 时先写入 timestamp 和 HMAC 签名。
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

// feishuBotSign 计算飞书机器人签名。注意这里 HMAC 的 key 是 timestamp+"\n"+secret，消息体为空，这是飞书文档规定的算法。
func feishuBotSign(timestamp, secret string) string {
	stringToSign := timestamp + "\n" + secret
	mac := hmac.New(sha256.New, []byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

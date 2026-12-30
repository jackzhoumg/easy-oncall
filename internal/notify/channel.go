package notify

import (
	"context"
	"net/http"
	"time"
)

// WeComAPIBase / FeishuAPIBase 可在测试里改成假服务器地址，生产环境留空则走官方域名。
var (
	WeComAPIBase  string
	FeishuAPIBase string
)

// Message 是发给 IM 渠道的统一消息。不同渠道实现各自把它翻译成企业微信/飞书的 payload。
type Message struct {
	IncidentID   string
	Title        string
	Severity     string
	Status       string
	Version      int
	UserID       string
	WeComUserID  string
	FeishuOpenID string
	Phone        string
	DisplayName  string
	ExternalID   string
	ResponseCode string
	Kind         string
	URL          string
}

// Action 是从 IM 回调里解析出的卡片操作，例如认领、延时、关闭。
type Action struct {
	IncidentID      string
	Type            string
	IMUserID        string
	Version         int
	DurationMinutes int
	Source          string
	Challenge       string
	Echo            string
	ResponseCode    string
}

// Channel 是通知渠道的策略/插件接口（strategy / plugin）。
// 企业微信机器人、企业微信应用、飞书机器人、飞书应用都实现同一组方法，发送层不必写一堆 if/else。
type Channel interface {
	Send(ctx context.Context, msg Message) error
	Update(ctx context.Context, msg Message) error
	ParseCallback(r *http.Request) (Action, error)
}

// ExternalIDer 可选接口：应用消息发送成功后能拿到平台侧消息 ID，后续才能更新卡片状态。
type ExternalIDer interface {
	LastExternalID() string
}

// StatusLabel 把内部英文状态转成值班同学能看懂的中文文案。
func StatusLabel(status string) string {
	switch status {
	case "Triggered":
		return "待认领"
	case "Acknowledged":
		return "已认领"
	case "Snoozed":
		return "已延时"
	case "Resolved":
		return "已关闭"
	case "Suppressed":
		return "已静默"
	default:
		return status
	}
}

// DefaultHTTPTimeout 是调用企业微信/飞书 API 的默认超时。没有超时的客户端可能把 worker 永久卡住。
const DefaultHTTPTimeout = 10 * time.Second

// HTTPClient 给外部 IM API 调用加上超时。没有超时的 HTTP 客户端可能把 worker 永久卡住。
func HTTPClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: DefaultHTTPTimeout}
}

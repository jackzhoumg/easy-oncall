package notify

import (
	"context"
	"net/http"
	"time"
)

var (
	WeComAPIBase  string
	FeishuAPIBase string
)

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
}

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

type Channel interface {
	Send(ctx context.Context, msg Message) error
	Update(ctx context.Context, msg Message) error
	ParseCallback(r *http.Request) (Action, error)
}

type ExternalIDer interface {
	LastExternalID() string
}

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

const DefaultHTTPTimeout = 10 * time.Second

func HTTPClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: DefaultHTTPTimeout}
}

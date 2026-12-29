package ingest

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Event 是接入层归一化后的告警事件。
// 不同监控系统的 payload 字段名不同，先转成统一结构，后面的去重、静默、升级才能共用一套逻辑。
type Event struct {
	Title       string
	Severity    string
	Status      string
	Fingerprint string
	Service     string
	AlertName   string
	Labels      map[string]string
	Annotations map[string]string
	EventID     string
	StartsAt    time.Time
}

// NormalizeWebhook 把自定义 webhook JSON 转成 Event。
// title / severity / status 必填；status 只接受 firing 或 resolved，这是告警生命周期的两个基本状态。
func NormalizeWebhook(payload any) (Event, error) {
	raw, err := asMap(payload)
	if err != nil {
		return Event{}, err
	}
	title := strings.TrimSpace(stringField(raw, "title"))
	severity := strings.TrimSpace(stringField(raw, "severity"))
	status := strings.TrimSpace(stringField(raw, "status"))
	if title == "" || severity == "" || status == "" {
		return Event{}, fmt.Errorf("title, severity, and status are required")
	}
	status = strings.ToLower(status)
	if status != "firing" && status != "resolved" {
		return Event{}, fmt.Errorf("status must be firing or resolved")
	}
	labels := stringMap(raw["labels"])
	annotations := stringMap(raw["annotations"])
	startsAt, err := parseStartsAt(raw["starts_at"])
	if err != nil {
		return Event{}, err
	}
	return Event{
		Title:       title,
		Severity:    MapSeverity(severity),
		Status:      status,
		Fingerprint: strings.TrimSpace(stringField(raw, "fingerprint")),
		Service:     strings.TrimSpace(stringField(raw, "service")),
		AlertName:   strings.TrimSpace(labels["alertname"]),
		Labels:      labels,
		Annotations: annotations,
		EventID:     strings.TrimSpace(stringField(raw, "event_id")),
		StartsAt:    startsAt,
	}, nil
}

// NormalizeAlertmanager 解析 Prometheus Alertmanager 的 webhook 数组。
// 一次 POST 可能带多条 alerts，所以返回切片。标题优先用 labels.alertname，没有则回退到 annotations.summary。
func NormalizeAlertmanager(payload any) ([]Event, error) {
	raw, err := asMap(payload)
	if err != nil {
		return nil, err
	}
	alerts, ok := raw["alerts"].([]any)
	if !ok {
		if typed, ok := raw["alerts"].([]map[string]any); ok {
			alerts = make([]any, 0, len(typed))
			for _, item := range typed {
				alerts = append(alerts, item)
			}
		} else {
			return nil, fmt.Errorf("alerts are required")
		}
	}
	if len(alerts) == 0 {
		return nil, fmt.Errorf("alerts are required")
	}
	out := make([]Event, 0, len(alerts))
	for _, item := range alerts {
		alert, err := asMap(item)
		if err != nil {
			return nil, err
		}
		status := strings.ToLower(strings.TrimSpace(stringField(alert, "status")))
		if status != "firing" && status != "resolved" {
			return nil, fmt.Errorf("status must be firing or resolved")
		}
		labels := stringMap(alert["labels"])
		annotations := stringMap(alert["annotations"])
		alertName := strings.TrimSpace(labels["alertname"])
		title := alertName
		if title == "" {
			title = strings.TrimSpace(annotations["summary"])
		}
		if title == "" {
			title = "alert"
		}
		// Alertmanager 官方字段是 startsAt（驼峰），也兼容 starts_at。
		startsAt, err := parseStartsAt(alert["startsAt"])
		if err != nil {
			startsAt, err = parseStartsAt(alert["starts_at"])
			if err != nil {
				return nil, err
			}
		}
		out = append(out, Event{
			Title:       title,
			Severity:    MapSeverity(labels["severity"]),
			Status:      status,
			Fingerprint: strings.TrimSpace(stringField(alert, "fingerprint")),
			Service:     strings.TrimSpace(labels["service"]),
			AlertName:   alertName,
			Labels:      labels,
			Annotations: annotations,
			EventID:     strings.TrimSpace(stringField(alert, "event_id")),
			StartsAt:    startsAt,
		})
	}
	return out, nil
}

// MapSeverity 把外部严重级别映射到内部 P1/P2/P3。
// critical/p1 → P1，warning/p2 → P2，其余一律 P3，避免未知级别把流程卡住。
func MapSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical", "p1":
		return "P1"
	case "warning", "p2":
		return "P2"
	default:
		return "P3"
	}
}

// asMap 把多种 JSON 形态统一成 map。接入层会收到已解码对象、原始字节或任意结构体，这里做适配。
func asMap(payload any) (map[string]any, error) {
	switch v := payload.(type) {
	case map[string]any:
		return v, nil
	case []byte:
		var raw map[string]any
		if err := json.Unmarshal(v, &raw); err != nil {
			return nil, err
		}
		return raw, nil
	case json.RawMessage:
		var raw map[string]any
		if err := json.Unmarshal(v, &raw); err != nil {
			return nil, err
		}
		return raw, nil
	default:
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("invalid payload")
		}
		var raw map[string]any
		if err := json.Unmarshal(b, &raw); err != nil {
			return nil, err
		}
		return raw, nil
	}
}

// stringField 读取字符串字段；非字符串则用 fmt.Sprint 转成文本，兼容数字型 ID。
func stringField(raw map[string]any, key string) string {
	v, ok := raw[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

// stringMap 把 labels/annotations 转成 map[string]string。JSON 解码后常见类型是 map[string]any。
func stringMap(v any) map[string]string {
	out := map[string]string{}
	if v == nil {
		return out
	}
	switch typed := v.(type) {
	case map[string]string:
		for k, val := range typed {
			out[k] = val
		}
	case map[string]any:
		for k, val := range typed {
			if val == nil {
				continue
			}
			out[k] = fmt.Sprint(val)
		}
	}
	return out
}

// parseStartsAt 解析 RFC3339 / RFC3339Nano 时间，并统一转到 UTC，避免时区导致统计窗口错位。
func parseStartsAt(v any) (time.Time, error) {
	if v == nil {
		return time.Time{}, nil
	}
	s, ok := v.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("invalid starts_at")
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, err = time.Parse(time.RFC3339, s)
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid starts_at")
	}
	return t.UTC(), nil
}

package ingest

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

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

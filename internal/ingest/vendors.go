package ingest

import (
	"fmt"
	"strings"
	"time"
)

// NormalizeNightingale 把夜莺告警回调转成统一 Event。
// 兼容 rule_name / title，severity 数字 1/2/3，以及 is_recovered。
func NormalizeNightingale(payload any) (Event, error) {
	raw, err := asMap(payload)
	if err != nil {
		return Event{}, err
	}
	title := strings.TrimSpace(stringField(raw, "rule_name"))
	if title == "" {
		title = strings.TrimSpace(stringField(raw, "title"))
	}
	if title == "" {
		return Event{}, fmt.Errorf("title is required")
	}
	status := "firing"
	if recovered, ok := raw["is_recovered"].(bool); ok && recovered {
		status = "resolved"
	}
	if rawStatus := strings.ToLower(strings.TrimSpace(stringField(raw, "status"))); rawStatus == "resolved" || rawStatus == "ok" {
		status = "resolved"
	}
	labels := stringMap(raw["tags_map"])
	if len(labels) == 0 {
		labels = stringMap(raw["labels"])
	}
	if ident := strings.TrimSpace(stringField(raw, "target_ident")); ident != "" && labels["instance"] == "" {
		labels["instance"] = ident
	}
	severity := stringField(raw, "severity")
	switch strings.TrimSpace(severity) {
	case "1":
		severity = "P1"
	case "2":
		severity = "P2"
	case "3":
		severity = "P3"
	}
	startsAt := time.Time{}
	if ts := strings.TrimSpace(stringField(raw, "trigger_time")); ts != "" {
		if parsed, err := parseStartsAt(ts); err == nil {
			startsAt = parsed
		} else if unix, convErr := parseUnix(ts); convErr == nil {
			startsAt = unix
		}
	}
	return Event{
		Title:       title,
		Severity:    MapSeverity(severity),
		Status:      status,
		Fingerprint: strings.TrimSpace(stringField(raw, "hash")),
		Service:     strings.TrimSpace(firstNonEmpty(labels["service"], stringField(raw, "service"))),
		AlertName:   title,
		Labels:      labels,
		Annotations: map[string]string{"summary": strings.TrimSpace(stringField(raw, "rule_note"))},
		EventID:     strings.TrimSpace(firstNonEmpty(stringField(raw, "id"), stringField(raw, "hash"))),
		StartsAt:    startsAt,
	}, nil
}

// NormalizeZabbix 把 Zabbix webhook 常见字段转成统一 Event。
func NormalizeZabbix(payload any) (Event, error) {
	raw, err := asMap(payload)
	if err != nil {
		return Event{}, err
	}
	title := strings.TrimSpace(firstNonEmpty(
		stringField(raw, "alert_subject"),
		stringField(raw, "subject"),
		stringField(raw, "trigger_name"),
		stringField(raw, "title"),
	))
	if title == "" {
		return Event{}, fmt.Errorf("title is required")
	}
	status := "firing"
	value := strings.TrimSpace(firstNonEmpty(stringField(raw, "event_value"), stringField(raw, "status")))
	if value == "0" || strings.EqualFold(value, "resolved") || strings.EqualFold(value, "ok") {
		status = "resolved"
	}
	severity := firstNonEmpty(stringField(raw, "event_nseverity"), stringField(raw, "severity"), stringField(raw, "priority"))
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "5", "disaster", "critical":
		severity = "P1"
	case "4", "high":
		severity = "P1"
	case "3", "average", "warning":
		severity = "P2"
	default:
		severity = MapSeverity(severity)
	}
	labels := stringMap(raw["labels"])
	if host := strings.TrimSpace(firstNonEmpty(stringField(raw, "host"), stringField(raw, "hostname"))); host != "" {
		labels["host"] = host
	}
	return Event{
		Title:       title,
		Severity:    MapSeverity(severity),
		Status:      status,
		Fingerprint: strings.TrimSpace(firstNonEmpty(stringField(raw, "event_id"), stringField(raw, "trigger_id"))),
		Service:     strings.TrimSpace(firstNonEmpty(stringField(raw, "service"), labels["service"])),
		AlertName:   title,
		Labels:      labels,
		Annotations: map[string]string{"summary": strings.TrimSpace(firstNonEmpty(stringField(raw, "alert_message"), stringField(raw, "message")))},
		EventID:     strings.TrimSpace(stringField(raw, "event_id")),
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func parseUnix(raw string) (time.Time, error) {
	var n int64
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return time.Time{}, fmt.Errorf("invalid unix")
		}
		n = n*10 + int64(ch-'0')
	}
	if n > 1e12 {
		n = n / 1000
	}
	if n <= 0 {
		return time.Time{}, fmt.Errorf("invalid unix")
	}
	return time.Unix(n, 0).UTC(), nil
}

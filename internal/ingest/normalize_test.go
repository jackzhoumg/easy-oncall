package ingest

import "testing"

func TestNormalizeWebhookRequiresTitleSeverityStatus(t *testing.T) {
	_, err := NormalizeWebhook(map[string]any{"severity": "P1", "status": "firing"})
	if err == nil {
		t.Fatal("expected error when title is missing")
	}
	_, err = NormalizeWebhook(map[string]any{"title": "x", "status": "firing"})
	if err == nil {
		t.Fatal("expected error when severity is missing")
	}
	_, err = NormalizeWebhook(map[string]any{"title": "x", "severity": "P1"})
	if err == nil {
		t.Fatal("expected error when status is missing")
	}
}

func TestNormalizeWebhookRejectsInvalidStatus(t *testing.T) {
	_, err := NormalizeWebhook(map[string]any{"title": "x", "severity": "P1", "status": "pending"})
	if err == nil {
		t.Fatal("expected error for invalid status")
	}
}

func TestNormalizeWebhookMapsSeverity(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"critical", "P1"},
		{"p1", "P1"},
		{"P1", "P1"},
		{"warning", "P2"},
		{"p2", "P2"},
		{"info", "P3"},
		{"unknown", "P3"},
		{"", "P3"},
	}
	for _, tc := range cases {
		payload := map[string]any{"title": "x", "severity": tc.in, "status": "firing"}
		if tc.in == "" {
			payload["severity"] = "mystery"
		}
		ev, err := NormalizeWebhook(payload)
		if err != nil {
			t.Fatalf("severity %q: %v", tc.in, err)
		}
		if ev.Severity != tc.want {
			t.Fatalf("severity %q got %s want %s", tc.in, ev.Severity, tc.want)
		}
	}
}

func TestNormalizeWebhookKeepsOptionalFields(t *testing.T) {
	ev, err := NormalizeWebhook(map[string]any{
		"title":       "HighError",
		"severity":    "critical",
		"status":      "resolved",
		"fingerprint": "fp-1",
		"service":     "checkout",
		"event_id":    "evt-1",
		"labels":      map[string]any{"pod": "a", "service": "from-label"},
		"annotations": map[string]any{"summary": "boom"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Title != "HighError" || ev.Status != "resolved" || ev.Fingerprint != "fp-1" {
		t.Fatalf("unexpected event %+v", ev)
	}
	if ev.Service != "checkout" || ev.EventID != "evt-1" {
		t.Fatalf("unexpected routing fields %+v", ev)
	}
	if ev.Labels["pod"] != "a" || ev.Annotations["summary"] != "boom" {
		t.Fatalf("labels/annotations %+v %+v", ev.Labels, ev.Annotations)
	}
}

func TestNormalizeAlertmanagerUsesAlertFingerprint(t *testing.T) {
	events, err := NormalizeAlertmanager(map[string]any{
		"alerts": []any{
			map[string]any{
				"status":      "firing",
				"fingerprint": "am-fp",
				"labels": map[string]any{
					"alertname": "HighError",
					"severity":  "critical",
					"service":   "checkout",
				},
				"annotations": map[string]any{"summary": "too many 5xx"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Fingerprint != "am-fp" {
		t.Fatalf("fingerprint %s", events[0].Fingerprint)
	}
	if events[0].Title != "HighError" && events[0].Title != "too many 5xx" {
		t.Fatalf("title %s", events[0].Title)
	}
	if events[0].Severity != "P1" || events[0].Status != "firing" {
		t.Fatalf("event %+v", events[0])
	}
}

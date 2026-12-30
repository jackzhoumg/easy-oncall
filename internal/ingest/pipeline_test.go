package ingest

import "testing"

func TestApplyFieldMappingFillsMissingStandardFields(t *testing.T) {
	payload := map[string]any{"rule_name": "cpu high", "level": "critical", "state": "firing"}
	mapped, err := ApplyFieldMapping(payload, []byte(`{"title":"rule_name","severity":"level","status":"state"}`))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := NormalizeWebhook(mapped)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Title != "cpu high" || ev.Severity != "P1" || ev.Status != "firing" {
		t.Fatalf("got %+v", ev)
	}
}

func TestDropMatchersSkipNoise(t *testing.T) {
	matchers, err := ParseMatchers([]byte(`[{"key":"env","op":"eq","value":"dev"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if !MatchLabels(map[string]string{"env": "dev"}, matchers) {
		t.Fatal("expected drop match")
	}
	if MatchLabels(map[string]string{"env": "prod"}, matchers) {
		t.Fatal("prod should not match")
	}
}

func TestEnrichLabelsKeepsUpstreamValue(t *testing.T) {
	got := EnrichLabels(map[string]string{"team": "pay"}, []byte(`{"team":"sre","cluster":"mgmt"}`))
	if got["team"] != "pay" || got["cluster"] != "mgmt" {
		t.Fatalf("got %#v", got)
	}
}

func TestNormalizeNightingaleRecovered(t *testing.T) {
	ev, err := NormalizeNightingale(map[string]any{
		"rule_name":    "disk full",
		"severity":     1,
		"is_recovered": true,
		"tags_map":     map[string]any{"service": "database"},
		"hash":         "abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Title != "disk full" || ev.Status != "resolved" || ev.Severity != "P1" || ev.Service != "database" {
		t.Fatalf("got %+v", ev)
	}
}

func TestNormalizeZabbixProblem(t *testing.T) {
	ev, err := NormalizeZabbix(map[string]any{
		"alert_subject":   "gateway 5xx",
		"event_nseverity": "4",
		"event_value":     "1",
		"event_id":        "99",
		"host":            "gw-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Title != "gateway 5xx" || ev.Status != "firing" || ev.Severity != "P1" || ev.Labels["host"] != "gw-1" {
		t.Fatalf("got %+v", ev)
	}
}

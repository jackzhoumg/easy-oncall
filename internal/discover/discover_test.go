package discover

import "testing"

func TestServiceDiscoveryDefaultsAndOptIn(t *testing.T) {
	off := ServiceMonitors(ServiceInput{Namespace: "prod", Name: "checkout", FirstPort: 8080})
	if len(off) != 0 {
		t.Fatalf("disabled service generated %d monitors", len(off))
	}
	got := ServiceMonitors(ServiceInput{
		Namespace: "prod", Name: "checkout", FirstPort: 8080,
		Annotations: map[string]string{EnabledKey: "true"},
	})
	if len(got) != 1 {
		t.Fatalf("got %d", len(got))
	}
	m := got[0]
	if m.Name != "auto-svc-prod-checkout" {
		t.Fatalf("name %s", m.Name)
	}
	if m.URL != "http://checkout.prod.svc:8080/healthz" {
		t.Fatalf("url %s", m.URL)
	}
	if m.IntervalSeconds != 30 || m.TimeoutSeconds != 5 || m.Severity != "P2" || m.Service != "checkout" {
		t.Fatalf("defaults %+v", m)
	}
	if len(m.Probes) != 1 || m.Probes[0] != "in-cluster" {
		t.Fatalf("probes %+v", m.Probes)
	}
}

func TestIngressDiscoveryPerHostAndSkipEmptyHost(t *testing.T) {
	got := IngressMonitors(IngressInput{
		Namespace: "prod", Name: "checkout",
		Annotations: map[string]string{EnabledKey: "true"},
		Hosts: []IngressHost{
			{Host: "www.example.com", TLS: true},
			{Host: "api.example.com", TLS: false},
			{Host: "", TLS: true},
		},
	})
	if len(got) != 2 {
		t.Fatalf("got %d", len(got))
	}
	if got[0].Name != "auto-ing-prod-checkout-www-example-com" {
		t.Fatalf("name %s", got[0].Name)
	}
	if got[0].URL != "https://www.example.com:443/" {
		t.Fatalf("url %s", got[0].URL)
	}
	if got[1].URL != "http://api.example.com:80/" {
		t.Fatalf("url %s", got[1].URL)
	}
	if got[0].Probes[0] != "public" {
		t.Fatalf("probe %v", got[0].Probes)
	}
}

func TestHandwrittenURLWins(t *testing.T) {
	if !ConflictsWithHandwritten("http://checkout.prod.svc:8080/healthz", []string{"http://checkout.prod.svc:8080/healthz"}) {
		t.Fatal("expected conflict")
	}
	if ConflictsWithHandwritten("http://checkout.prod.svc:8080/healthz", []string{"http://other"}) {
		t.Fatal("unexpected conflict")
	}
}

func TestServiceAndIngressTogetherMakeTwoMonitors(t *testing.T) {
	svc := ServiceMonitors(ServiceInput{
		Namespace: "prod", Name: "checkout", FirstPort: 8080,
		Annotations: map[string]string{EnabledKey: "true"},
	})
	ing := IngressMonitors(IngressInput{
		Namespace: "prod", Name: "checkout",
		Annotations: map[string]string{EnabledKey: "true"},
		Hosts:       []IngressHost{{Host: "www.example.com", TLS: true}},
	})
	if len(svc)+len(ing) != 2 {
		t.Fatalf("got %d", len(svc)+len(ing))
	}
}

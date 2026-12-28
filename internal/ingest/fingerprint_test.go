package ingest

import "testing"

func TestFingerprintIgnoresConfiguredLabels(t *testing.T) {
	a := Fingerprint("checkout", "HighError", map[string]string{"pod": "a", "job": "api"}, []string{"pod"})
	b := Fingerprint("checkout", "HighError", map[string]string{"pod": "b", "job": "api"}, []string{"pod"})
	if a != b {
		t.Fatal("expected same fingerprint after ignoring pod")
	}
}

func TestFingerprintChangesWhenKeptLabelDiffers(t *testing.T) {
	a := Fingerprint("checkout", "HighError", map[string]string{"pod": "a", "job": "api"}, []string{"pod"})
	b := Fingerprint("checkout", "HighError", map[string]string{"pod": "a", "job": "web"}, []string{"pod"})
	if a == b {
		t.Fatal("expected different fingerprint when job differs")
	}
}

func TestFingerprintIsStableAcrossLabelOrder(t *testing.T) {
	a := Fingerprint("checkout", "HighError", map[string]string{"job": "api", "env": "prod"}, nil)
	b := Fingerprint("checkout", "HighError", map[string]string{"env": "prod", "job": "api"}, nil)
	if a != b {
		t.Fatal("expected same fingerprint regardless of label map iteration order")
	}
	if a == "" {
		t.Fatal("fingerprint must not be empty")
	}
}

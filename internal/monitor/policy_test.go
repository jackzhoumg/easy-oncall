package monitor

import "testing"

func TestDenyLoopbackEvenWhenPrivateAllowed(t *testing.T) {
	err := CheckTarget("127.0.0.1", true)
	if err == nil || err.Error() != "target_denied" {
		t.Fatalf("got %v", err)
	}
}

func TestDenyMetadataAddress(t *testing.T) {
	err := CheckTarget("169.254.169.254", true)
	if err == nil || err.Error() != "target_denied" {
		t.Fatalf("got %v", err)
	}
}

func TestDenyPrivateWhenNotAllowed(t *testing.T) {
	err := CheckTarget("10.0.0.8", false)
	if err == nil || err.Error() != "private_target_denied" {
		t.Fatalf("got %v", err)
	}
}

func TestAllowPrivateWhenEnabled(t *testing.T) {
	if err := CheckTarget("10.0.0.8", true); err != nil {
		t.Fatal(err)
	}
}

func TestAllowPublicTarget(t *testing.T) {
	if err := CheckTarget("1.1.1.1", false); err != nil {
		t.Fatal(err)
	}
}

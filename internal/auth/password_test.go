package auth

import "testing"

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("admin-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "admin-pass") {
		t.Fatal("expected password to match")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("expected password to fail")
	}
}

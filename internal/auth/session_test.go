package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestNewTokenStoresSHA256Hash(t *testing.T) {
	plain, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(plain)
	if err != nil {
		t.Fatalf("plain token is not hex: %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("expected 32 random bytes, got %d", len(raw))
	}
	sum := sha256.Sum256([]byte(plain))
	want := hex.EncodeToString(sum[:])
	if hash != want {
		t.Fatalf("hash = %s, want SHA256 hex %s", hash, want)
	}
	if HashToken(plain) != hash {
		t.Fatal("HashToken should match NewToken hash")
	}
	if hash == plain {
		t.Fatal("stored hash must not equal plaintext token")
	}
}

func TestNewTokenIsUnique(t *testing.T) {
	a, _, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("expected unique tokens")
	}
}

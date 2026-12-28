package crypto

import (
	"bytes"
	"testing"
)

func TestEncryptRoundTripHidesPlaintext(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	ct, suffix, err := Encrypt(key, "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if suffix != "oken" {
		t.Fatalf("suffix %s", suffix)
	}
	plain, err := Decrypt(key, ct)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "secret-token" {
		t.Fatal(plain)
	}
}

func TestEncryptCiphertextDoesNotContainPlaintext(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	ct, _, err := Encrypt(key, "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("secret-token")) {
		t.Fatal("ciphertext contains plaintext")
	}
}

func TestDecryptRejectsWrongKey(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	ct, _, err := Encrypt(key, "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decrypt([]byte("abcdef0123456789abcdef0123456789"), ct); err == nil {
		t.Fatal("expected decrypt failure with wrong key")
	}
}

func TestEncryptShortSecretUsesWholeValueAsSuffix(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	_, suffix, err := Encrypt(key, "ab")
	if err != nil {
		t.Fatal(err)
	}
	if suffix != "ab" {
		t.Fatalf("suffix %s", suffix)
	}
}

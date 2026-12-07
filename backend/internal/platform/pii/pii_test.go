package pii

import (
	"bytes"
	"strings"
	"testing"
)

func TestEncryptDecryptAndScope(t *testing.T) {
	p, err := New(bytes.Repeat([]byte("k"), 32))
	if err != nil {
		t.Fatal(err)
	}
	ct, err := p.Encrypt("1199080012345678", "org-a")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ct, "1199080012345678") {
		t.Fatal("ciphertext must not contain the plaintext")
	}
	got, err := p.Decrypt(ct, "org-a")
	if err != nil || got != "1199080012345678" {
		t.Fatalf("round trip failed: %q %v", got, err)
	}
	if _, err := p.Decrypt(ct, "org-b"); err == nil {
		t.Fatal("ciphertext must not decrypt under another organization")
	}
	ct2, _ := p.Encrypt("1199080012345678", "org-a")
	if ct == ct2 {
		t.Fatal("encryption must be randomized")
	}
}

func TestBlindIndex(t *testing.T) {
	p, _ := New(bytes.Repeat([]byte("k"), 32))
	a := p.BlindIndex("org-a", "123")
	if a != p.BlindIndex("org-a", "123") {
		t.Fatal("blind index must be deterministic")
	}
	if a == p.BlindIndex("org-b", "123") || a == p.BlindIndex("org-a", "124") {
		t.Fatal("blind index must depend on scope and value")
	}
	other, _ := New(bytes.Repeat([]byte("x"), 32))
	if a == other.BlindIndex("org-a", "123") {
		t.Fatal("blind index must depend on the key")
	}
	if _, err := New([]byte("short")); err == nil {
		t.Fatal("short key must be rejected")
	}
}

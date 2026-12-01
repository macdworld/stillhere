package main

import (
	"strings"
	"testing"
)

func TestCryptoRoundTrip(t *testing.T) {
	plaintext := "Domains: example.com renews yearly. Server: shut down the VPS in Frankfurt."
	pass := "correct horse battery staple"
	bundle, err := EncryptNote(plaintext, pass)
	if err != nil {
		t.Fatalf("EncryptNote: %v", err)
	}
	if err := ValidateBundle(bundle); err != nil {
		t.Fatalf("ValidateBundle(own output): %v", err)
	}
	got, err := DecryptNote(bundle, pass)
	if err != nil {
		t.Fatalf("DecryptNote: %v", err)
	}
	if got != plaintext {
		t.Fatalf("round trip mismatch: got %q", got)
	}
	// Two encryptions of the same text must differ (random salt/IV).
	bundle2, err := EncryptNote(plaintext, pass)
	if err != nil {
		t.Fatalf("EncryptNote: %v", err)
	}
	if bundle == bundle2 {
		t.Fatalf("encryption is deterministic, expected random salt/IV")
	}
	if got, err := DecryptNote(bundle2, pass); err != nil || got != plaintext {
		t.Fatalf("second bundle round trip: %q, %v", got, err)
	}
}

func TestCryptoWrongPassphrase(t *testing.T) {
	bundle, err := EncryptNote("secret", "right-pass")
	if err != nil {
		t.Fatalf("EncryptNote: %v", err)
	}
	if _, err := DecryptNote(bundle, "wrong-pass"); err == nil {
		t.Fatalf("expected decryption failure with wrong passphrase")
	}
}

func TestCryptoTampered(t *testing.T) {
	bundle, err := EncryptNote("secret", "pass")
	if err != nil {
		t.Fatalf("EncryptNote: %v", err)
	}
	// Flip a character inside the base64 data field.
	idx := strings.LastIndex(bundle, `"data":"`)
	if idx < 0 {
		t.Fatalf("bundle has no data field: %s", bundle)
	}
	pos := idx + len(`"data":"`)
	b := []byte(bundle)
	if b[pos] == 'A' {
		b[pos] = 'B'
	} else {
		b[pos] = 'A'
	}
	if _, err := DecryptNote(string(b), "pass"); err == nil {
		t.Fatalf("expected decryption failure for tampered ciphertext")
	}
}

func TestCryptoBadBundle(t *testing.T) {
	for _, bad := range []string{
		"",
		"not json",
		`{"v":2,"kdf":"PBKDF2-SHA256","iter":100000,"salt":"AAAA","iv":"AAAA","data":"AAAA"}`,
		`{"v":1,"kdf":"scrypt","iter":100000,"salt":"AAAA","iv":"AAAA","data":"AAAA"}`,
	} {
		if err := ValidateBundle(bad); err == nil {
			t.Errorf("ValidateBundle(%q) should fail", bad)
		}
		if _, err := DecryptNote(bad, "pass"); err == nil {
			t.Errorf("DecryptNote(%q) should fail", bad)
		}
	}
}

func TestRandomToken(t *testing.T) {
	a, err := RandomToken(16)
	if err != nil {
		t.Fatalf("RandomToken: %v", err)
	}
	if len(a) != 32 {
		t.Fatalf("16-byte token should be 32 hex chars, got %d", len(a))
	}
	b, _ := RandomToken(16)
	if a == b {
		t.Fatalf("tokens must differ")
	}
}

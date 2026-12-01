package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"golang.org/x/crypto/pbkdf2"
)

// Crypto parameters. These MUST match the browser-side WebCrypto code in the
// templates (templates/dashboard.html, templates/decrypt.html):
// PBKDF2-HMAC-SHA256, 100000 iterations, 32-byte key, 16-byte salt,
// AES-256-GCM with a 12-byte IV and a 16-byte tag (appended to the ciphertext,
// which is how both Go's cipher.AEAD and WebCrypto AES-GCM behave).
const (
	pbkdf2Iterations = 100000
	saltLen          = 16
	ivLen            = 12
	keyLen           = 32
)

// noteBundle is the JSON envelope for one encrypted handover note. The server
// stores this blob as-is; only the ciphertext, salt and IV are inside.
type noteBundle struct {
	V    int    `json:"v"`
	KDF  string `json:"kdf"`
	Iter int    `json:"iter"`
	Salt string `json:"salt"`
	IV   string `json:"iv"`
	Data string `json:"data"`
}

func deriveKey(passphrase string, salt []byte) []byte {
	return pbkdf2.Key([]byte(passphrase), salt, pbkdf2Iterations, keyLen, sha256.New)
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func b64dec(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

// EncryptNote encrypts plaintext under passphrase and returns the bundle JSON.
// Used by tests and by the /decrypt self-check; production encryption happens
// in the browser so the passphrase never reaches the server.
func EncryptNote(plaintext, passphrase string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	iv := make([]byte, ivLen)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, iv, []byte(plaintext), nil)
	b := noteBundle{
		V: 1, KDF: "PBKDF2-SHA256", Iter: pbkdf2Iterations,
		Salt: b64(salt), IV: b64(iv), Data: b64(ct),
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DecryptNote reverses EncryptNote. It exists so the bundle format is covered
// by unit tests; the server never calls it with a real passphrase.
func DecryptNote(bundleJSON, passphrase string) (string, error) {
	var b noteBundle
	if err := json.Unmarshal([]byte(bundleJSON), &b); err != nil {
		return "", fmt.Errorf("invalid bundle: %w", err)
	}
	if b.V != 1 || b.KDF != "PBKDF2-SHA256" || b.Iter != pbkdf2Iterations {
		return "", errors.New("unsupported bundle version or parameters")
	}
	salt, err := b64dec(b.Salt)
	if err != nil || len(salt) != saltLen {
		return "", errors.New("invalid salt")
	}
	iv, err := b64dec(b.IV)
	if err != nil || len(iv) != ivLen {
		return "", errors.New("invalid IV")
	}
	ct, err := b64dec(b.Data)
	if err != nil {
		return "", errors.New("invalid ciphertext")
	}
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	pt, err := gcm.Open(nil, iv, ct, nil)
	if err != nil {
		return "", errors.New("decryption failed: wrong passphrase or corrupted data")
	}
	return string(pt), nil
}

// ValidateBundle checks that s parses as a note bundle with sane fields.
func ValidateBundle(s string) error {
	var b noteBundle
	if err := json.Unmarshal([]byte(s), &b); err != nil {
		return fmt.Errorf("not a valid bundle: %w", err)
	}
	if b.V != 1 || b.KDF != "PBKDF2-SHA256" || b.Iter != pbkdf2Iterations {
		return errors.New("unsupported bundle version or parameters")
	}
	if _, err := b64dec(b.Salt); err != nil {
		return errors.New("invalid salt")
	}
	if _, err := b64dec(b.IV); err != nil {
		return errors.New("invalid IV")
	}
	if _, err := b64dec(b.Data); err != nil {
		return errors.New("invalid ciphertext")
	}
	return nil
}

// RandomToken returns n random bytes as hex.
func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// formatInt formats an int64 for meta storage.
func formatInt(n int64) string { return strconv.FormatInt(n, 10) }

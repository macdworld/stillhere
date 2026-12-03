package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMailerFromEnvAPIKey(t *testing.T) {
	t.Setenv("BREVO_API_KEY", "xkeysib-test")
	t.Setenv("SMTP_HOST", "")
	m := MailerFromEnv()
	if !m.Enabled {
		t.Fatal("mailer should be enabled with BREVO_API_KEY set")
	}
	if m.APIKey != "xkeysib-test" {
		t.Fatalf("APIKey = %q, want %q", m.APIKey, "xkeysib-test")
	}
}

func TestMailerFromEnvSMTPFallback(t *testing.T) {
	t.Setenv("BREVO_API_KEY", "")
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_PORT", "587")
	t.Setenv("SMTP_USER", "user@example.com")
	t.Setenv("SMTP_PASS", "secret")
	m := MailerFromEnv()
	if !m.Enabled || m.APIKey != "" {
		t.Fatalf("expected SMTP mailer, got %+v", m)
	}
	if m.Host != "smtp.example.com" || m.Port != 587 {
		t.Fatalf("host/port = %s:%d", m.Host, m.Port)
	}
}

func TestMailerFromEnvDryRun(t *testing.T) {
	t.Setenv("BREVO_API_KEY", "")
	t.Setenv("SMTP_HOST", "")
	m := MailerFromEnv()
	if m.Enabled {
		t.Fatal("mailer should be disabled with no API key and no SMTP host")
	}
	if err := m.Send("a@b.c", "subj", "body"); err != nil {
		t.Fatalf("dry-run Send should return nil, got %v", err)
	}
}

func TestSendViaBrevoAPI(t *testing.T) {
	var gotKey, gotBody string
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("api-key")
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"messageId":"<test-id@smtp-relay>","message":"success"}`))
	}))
	defer srv.Close()

	oldBase := brevoAPIBase
	brevoAPIBase = srv.URL
	defer func() { brevoAPIBase = oldBase }()

	m := &Mailer{From: "sender@example.com", APIKey: "xkeysib-test", Enabled: true}
	if err := m.Send("to@example.com", "hi", "hello"); err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if gotKey != "xkeysib-test" {
		t.Fatalf("api-key header = %q", gotKey)
	}
	if gotPath != "/v3/smtp/email" {
		t.Fatalf("path = %q", gotPath)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(gotBody), &payload); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if payload["subject"] != "hi" || payload["textContent"] != "hello" {
		t.Fatalf("unexpected payload: %s", gotBody)
	}
	sender, _ := payload["sender"].(map[string]any)
	if sender["email"] != "sender@example.com" {
		t.Fatalf("sender = %v", sender)
	}
}

func TestSendViaBrevoAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Key not found","code":"unauthorized"}`))
	}))
	defer srv.Close()

	oldBase := brevoAPIBase
	brevoAPIBase = srv.URL
	defer func() { brevoAPIBase = oldBase }()

	m := &Mailer{From: "sender@example.com", APIKey: "bad-key", Enabled: true}
	err := m.Send("to@example.com", "hi", "hello")
	if err == nil {
		t.Fatal("expected error on 401, got nil")
	}
	if !strings.Contains(err.Error(), "Key not found") {
		t.Fatalf("error should carry Brevo's message, got %v", err)
	}
}

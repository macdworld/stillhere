package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

// brevoAPIBase is the Brevo transactional email API endpoint. Overridden in
// tests to point at a local test server.
var brevoAPIBase = "https://api.brevo.com"

// Mailer sends email. Two transports are supported:
//
//   - Brevo HTTPS API (preferred): set BREVO_API_KEY. The app POSTs to
//     https://api.brevo.com/v3/smtp/email, which works on hosts where
//     outbound SMTP ports are blocked.
//   - SMTP: set SMTP_HOST (and SMTP_PORT/SMTP_USER/SMTP_PASS/SMTP_FROM).
//     Used only when no API key is set.
//
// If neither is set, it is a dry-run mailer: it logs what it would have
// sent and returns nil, so the app works without any mail configuration.
type Mailer struct {
	Host    string
	Port    int
	User    string
	Pass    string
	From    string
	UseTLS  bool   // implicit TLS (port 465 style); otherwise opportunistic STARTTLS
	APIKey  string // Brevo API key; when set, the HTTPS API is used
	Enabled bool
}

func MailerFromEnv() *Mailer {
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if from == "" {
		from = strings.TrimSpace(os.Getenv("SMTP_USER"))
	}
	m := &Mailer{From: from, APIKey: os.Getenv("BREVO_API_KEY")}
	if m.APIKey != "" {
		m.Enabled = true
		return m
	}
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	if host == "" {
		return m // disabled: dry-run mode
	}
	port := 587
	if p := strings.TrimSpace(os.Getenv("SMTP_PORT")); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	m.Host = host
	m.Port = port
	m.User = strings.TrimSpace(os.Getenv("SMTP_USER"))
	m.Pass = os.Getenv("SMTP_PASS")
	m.UseTLS = strings.EqualFold(strings.TrimSpace(os.Getenv("SMTP_TLS")), "true")
	m.Enabled = true
	return m
}

// Send delivers a plain-text email. In dry-run mode it logs instead.
func (m *Mailer) Send(to, subject, body string) error {
	if !m.Enabled {
		log.Printf("[email dry-run] to=%s subject=%q\n%s", to, subject, body)
		return nil
	}
	if m.From == "" {
		return fmt.Errorf("SMTP_FROM/SMTP_USER is empty")
	}
	if m.APIKey != "" {
		return m.sendViaBrevoAPI(to, subject, body)
	}
	return m.sendViaSMTP(to, subject, body)
}

// sendViaBrevoAPI delivers through Brevo's transactional email API over
// HTTPS. The API key is sent as a header and never logged.
func (m *Mailer) sendViaBrevoAPI(to, subject, body string) error {
	payload, err := json.Marshal(map[string]any{
		"sender":      map[string]string{"email": m.From, "name": "StillHere"},
		"to":          []map[string]string{{"email": to}},
		"subject":     subject,
		"textContent": body,
	})
	if err != nil {
		return fmt.Errorf("brevo api payload: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, brevoAPIBase+"/v3/smtp/email", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("brevo api request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api-key", m.APIKey)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("brevo api call: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusCreated {
		var apiErr struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		_ = json.Unmarshal(respBody, &apiErr)
		if apiErr.Message != "" {
			return fmt.Errorf("brevo api error %d: %s", resp.StatusCode, apiErr.Message)
		}
		return fmt.Errorf("brevo api error %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	log.Printf("email sent via Brevo API to=%s subject=%q", to, subject)
	return nil
}

// sendViaSMTP delivers over SMTP (STARTTLS, or implicit TLS on port 465
// style when UseTLS is set).
func (m *Mailer) sendViaSMTP(to, subject, body string) error {
	msg := "From: " + m.From + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n" + body
	addr := fmt.Sprintf("%s:%d", m.Host, m.Port)

	var auth smtp.Auth
	if m.User != "" {
		auth = smtp.PlainAuth("", m.User, m.Pass, m.Host)
	}

	if m.UseTLS {
		tlsCfg := &tls.Config{ServerName: m.Host}
		conn, err := tls.Dial("tcp", addr, tlsCfg)
		if err != nil {
			return fmt.Errorf("smtp tls dial: %w", err)
		}
		c, err := smtp.NewClient(conn, m.Host)
		if err != nil {
			return fmt.Errorf("smtp client: %w", err)
		}
		defer c.Close()
		if auth != nil {
			if err := c.Auth(auth); err != nil {
				return fmt.Errorf("smtp auth: %w", err)
			}
		}
		if err := c.Mail(m.From); err != nil {
			return fmt.Errorf("smtp mail from: %w", err)
		}
		if err := c.Rcpt(to); err != nil {
			return fmt.Errorf("smtp rcpt: %w", err)
		}
		w, err := c.Data()
		if err != nil {
			return fmt.Errorf("smtp data: %w", err)
		}
		if _, err := w.Write([]byte(msg)); err != nil {
			return fmt.Errorf("smtp write: %w", err)
		}
		if err := w.Close(); err != nil {
			return fmt.Errorf("smtp data close: %w", err)
		}
		return c.Quit()
	}

	// Plain connection; net/smtp upgrades to STARTTLS when the server offers it.
	if err := smtp.SendMail(addr, auth, m.From, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	return nil
}

package main

import (
	"crypto/tls"
	"fmt"
	"log"
	"net/smtp"
	"os"
	"strconv"
	"strings"
)

// Mailer sends email over SMTP. If SMTP_HOST is not set, it is a dry-run
// mailer: it logs what it would have sent and returns nil, so the app works
// without any mail configuration.
type Mailer struct {
	Host    string
	Port    int
	User    string
	Pass    string
	From    string
	UseTLS  bool // implicit TLS (port 465 style); otherwise opportunistic STARTTLS
	Enabled bool
}

func MailerFromEnv() *Mailer {
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	if host == "" {
		return &Mailer{Enabled: false}
	}
	port := 587
	if p := strings.TrimSpace(os.Getenv("SMTP_PORT")); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if from == "" {
		from = strings.TrimSpace(os.Getenv("SMTP_USER"))
	}
	return &Mailer{
		Host:    host,
		Port:    port,
		User:    strings.TrimSpace(os.Getenv("SMTP_USER")),
		Pass:    os.Getenv("SMTP_PASS"),
		From:    from,
		UseTLS:  strings.EqualFold(strings.TrimSpace(os.Getenv("SMTP_TLS")), "true"),
		Enabled: true,
	}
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

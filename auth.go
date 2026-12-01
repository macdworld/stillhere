package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type ctxKey string

const (
	ctxUsername ctxKey = "username"
	ctxCSRF     ctxKey = "csrf"
)

func hashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

func checkPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// createSession issues a random session token, stores its hash, and sets the cookie.
func createSession(w http.ResponseWriter, s *Store) error {
	token, err := RandomToken(32)
	if err != nil {
		return err
	}
	csrf, err := RandomToken(16)
	if err != nil {
		return err
	}
	exp := time.Now().Add(30 * 24 * time.Hour)
	if err := s.CreateSession(hashToken(token), csrf, exp); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "stillhere_session",
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func clearSession(w http.ResponseWriter, r *http.Request, s *Store) {
	if c, err := r.Cookie("stillhere_session"); err == nil {
		_ = s.DeleteSession(hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "stillhere_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// sessionAuth validates the session cookie. Returns username, CSRF token, ok.
func sessionAuth(r *http.Request, s *Store) (string, string, bool) {
	c, err := r.Cookie("stillhere_session")
	if err != nil || c.Value == "" {
		return "", "", false
	}
	csrf, ok, err := s.GetSession(hashToken(c.Value))
	if err != nil || !ok {
		return "", "", false
	}
	username, _, exists, err := s.GetAdmin()
	if err != nil || !exists {
		return "", "", false
	}
	return username, csrf, true
}

// requireAuth wraps handlers that need a logged-in admin.
func requireAuth(s *Store, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, csrf, ok := sessionAuth(r, s)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), ctxUsername, username)
		ctx = context.WithValue(ctx, ctxCSRF, csrf)
		next(w, r.WithContext(ctx))
	}
}

// requireSetup redirects to /setup when no admin exists yet.
func requireSetup(s *Store, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _, exists, err := s.GetAdmin()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if !exists {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

// checkCSRF validates the per-session CSRF token on authenticated POSTs.
func checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	want, _ := r.Context().Value(ctxCSRF).(string)
	if want == "" || r.FormValue("csrf_token") != want {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}

package main

import (
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
)

type app struct {
	store   *Store
	mailer  *Mailer
	baseURL string
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.handleRoot)
	mux.HandleFunc("GET /setup", a.handleSetupGet)
	mux.HandleFunc("POST /setup", a.handleSetupPost)
	mux.HandleFunc("GET /login", a.handleLoginGet)
	mux.HandleFunc("POST /login", a.handleLoginPost)
	mux.HandleFunc("POST /logout", requireAuth(a.store, a.handleLogout))
	mux.HandleFunc("GET /dashboard", requireSetup(a.store, requireAuth(a.store, a.handleDashboard)))
	mux.HandleFunc("POST /api/settings", requireAuth(a.store, a.handleSettings))
	mux.HandleFunc("POST /api/contacts/add", requireAuth(a.store, a.handleContactAdd))
	mux.HandleFunc("POST /api/contacts/delete", requireAuth(a.store, a.handleContactDelete))
	mux.HandleFunc("POST /api/notes/add", requireAuth(a.store, a.handleNoteAdd))
	mux.HandleFunc("POST /api/notes/delete", requireAuth(a.store, a.handleNoteDelete))
	mux.HandleFunc("POST /api/checkin", requireAuth(a.store, a.handleCheckinButton))
	mux.HandleFunc("POST /api/checkin-token/regenerate", requireAuth(a.store, a.handleCheckinTokenRegen))
	mux.HandleFunc("POST /api/test-mail", requireAuth(a.store, a.handleTestMail))
	mux.HandleFunc("GET /checkin/{token}", a.handleCheckinURL)
	mux.HandleFunc("GET /decrypt", a.handleDecryptGet)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "ok")
	})
	return mux
}

func (a *app) handleRoot(w http.ResponseWriter, r *http.Request) {
	_, _, exists, err := a.store.GetAdmin()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !exists {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	if _, _, ok := sessionAuth(r, a.store); ok {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---- setup & login ----

func (a *app) handleSetupGet(w http.ResponseWriter, r *http.Request) {
	if _, _, exists, _ := a.store.GetAdmin(); exists {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	render(w, "setup.html", nil)
}

func (a *app) handleSetupPost(w http.ResponseWriter, r *http.Request) {
	if _, _, exists, _ := a.store.GetAdmin(); exists {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	ownerEmail := strings.TrimSpace(r.FormValue("owner_email"))
	interval, _ := strconv.Atoi(r.FormValue("interval_days"))
	if username == "" || len(password) < 8 {
		render(w, "setup.html", map[string]any{"Error": "Username is required and the password must be at least 8 characters."})
		return
	}
	if ownerEmail != "" {
		if _, err := mail.ParseAddress(ownerEmail); err != nil {
			render(w, "setup.html", map[string]any{"Error": "Owner email looks invalid."})
			return
		}
	}
	if interval < 1 || interval > 365 {
		interval = 7
	}
	hash, err := hashPassword(password)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := a.store.CreateAdmin(username, hash); err != nil {
		http.Error(w, "could not create admin: "+err.Error(), http.StatusInternalServerError)
		return
	}
	_ = a.store.SetOwnerEmail(ownerEmail)
	_ = a.store.SetIntervalDays(interval)
	_ = a.store.SetLastCheckin(time.Now().UTC()) // the clock starts at setup
	token, err := RandomToken(16)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	_ = a.store.SetCheckinToken(token)
	if err := createSession(w, a.store); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	log.Printf("setup complete for user %q", username)
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func (a *app) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := sessionAuth(r, a.store); ok {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	render(w, "login.html", nil)
}

func (a *app) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	storedUser, storedHash, exists, err := a.store.GetAdmin()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !exists || storedUser != username || !checkPassword(storedHash, password) {
		render(w, "login.html", map[string]any{"Error": "Invalid username or password."})
		return
	}
	if err := createSession(w, a.store); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func (a *app) handleLogout(w http.ResponseWriter, r *http.Request) {
	clearSession(w, r, a.store)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---- dashboard ----

func (a *app) handleDashboard(w http.ResponseWriter, r *http.Request) {
	username, _ := r.Context().Value(ctxUsername).(string)
	csrf, _ := r.Context().Value(ctxCSRF).(string)
	last, _, _ := a.store.GetLastCheckin()
	interval, _ := a.store.GetIntervalDays()
	ownerEmail, _ := a.store.GetOwnerEmail()
	contacts, _ := a.store.ListContacts()
	notes, _ := a.store.ListNotes()
	token, _, _ := a.store.GetCheckinToken()
	triggeredFor, _ := a.store.GetMarker("triggered_for")
	now := time.Now().UTC()
	status := StatusString(now, last, interval, triggeredFor)
	statusClass := "status-ok"
	if strings.HasPrefix(status, "due within") {
		statusClass = "status-warn"
	} else if strings.HasPrefix(status, "overdue") || status == "handover triggered" {
		statusClass = "status-bad"
	}
	data := map[string]any{
		"Username":    username,
		"CSRF":        csrf,
		"Status":      status,
		"StatusClass": statusClass,
		"LastCheckin": last.Format(time.RFC1123),
		"Deadline":    Deadline(last, interval).Format(time.RFC1123),
		"Interval":    interval,
		"OwnerEmail":  ownerEmail,
		"Contacts":    contacts,
		"Notes":       notes,
		"CheckinURL":  strings.TrimSuffix(a.baseURL, "/") + "/checkin/" + token,
		"DecryptURL":  strings.TrimSuffix(a.baseURL, "/") + "/decrypt",
		"Notice":      r.URL.Query().Get("notice"),
	}
	render(w, "dashboard.html", data)
}

func (a *app) handleSettings(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	interval, err := strconv.Atoi(r.FormValue("interval_days"))
	if err != nil || interval < 1 || interval > 365 {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	email := strings.TrimSpace(r.FormValue("owner_email"))
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil {
			http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
			return
		}
	}
	_ = a.store.SetIntervalDays(interval)
	_ = a.store.SetOwnerEmail(email)
	http.Redirect(w, r, "/dashboard?notice=Settings+saved", http.StatusSeeOther)
}

func (a *app) handleContactAdd(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	email := strings.TrimSpace(r.FormValue("email"))
	if name == "" || email == "" {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	if _, err := a.store.AddContact(name, email); err != nil {
		http.Error(w, "could not add contact", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/dashboard?notice=Contact+added", http.StatusSeeOther)
}

func (a *app) handleContactDelete(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_ = a.store.DeleteContact(id)
	http.Redirect(w, r, "/dashboard?notice=Contact+removed", http.StatusSeeOther)
}

// handleNoteAdd stores an already-encrypted bundle (encrypted in the browser).
// The server validates the bundle format but never sees the passphrase.
func (a *app) handleNoteAdd(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	bundle := strings.TrimSpace(r.FormValue("bundle"))
	if title == "" || bundle == "" {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	if err := ValidateBundle(bundle); err != nil {
		render(w, "dashboard.html", map[string]any{"Error": "Invalid encrypted bundle: " + err.Error()})
		return
	}
	if _, err := a.store.AddNote(title, bundle); err != nil {
		http.Error(w, "could not save note", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/dashboard?notice=Encrypted+note+saved", http.StatusSeeOther)
}

func (a *app) handleNoteDelete(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_ = a.store.DeleteNote(id)
	http.Redirect(w, r, "/dashboard?notice=Note+deleted", http.StatusSeeOther)
}

func (a *app) handleCheckinButton(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	_ = a.store.SetLastCheckin(time.Now().UTC())
	log.Printf("check-in recorded (dashboard button)")
	http.Redirect(w, r, "/dashboard?notice=Checked+in", http.StatusSeeOther)
}

func (a *app) handleCheckinTokenRegen(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	token, err := RandomToken(16)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	_ = a.store.SetCheckinToken(token)
	http.Redirect(w, r, "/dashboard?notice=Check-in+link+regenerated", http.StatusSeeOther)
}

// handleTestMail sends a test email to the owner address, so delivery can
// be verified end to end without waiting for a scheduled reminder.
func (a *app) handleTestMail(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r) {
		return
	}
	ownerEmail, _ := a.store.GetOwnerEmail()
	if ownerEmail == "" {
		http.Redirect(w, r, "/dashboard?notice=Set+your+email+in+Settings+first", http.StatusSeeOther)
		return
	}
	if !a.mailer.Enabled {
		http.Redirect(w, r, "/dashboard?notice=Email+is+not+configured", http.StatusSeeOther)
		return
	}
	if err := a.mailer.Send(ownerEmail, "[StillHere] Test email", "This is a test email from StillHere. If you received this, email delivery works."); err != nil {
		log.Printf("test email failed: %v", err)
		http.Redirect(w, r, "/dashboard?notice=Test+email+failed,+see+server+log", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/dashboard?notice=Test+email+sent", http.StatusSeeOther)
}

// handleCheckinURL records a check-in from the secret link. The token is a
// secret by design: anyone with the link can check in, no one else can.
func (a *app) handleCheckinURL(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	stored, ok, err := a.store.GetCheckinToken()
	if err != nil || !ok || token == "" || token != stored {
		http.Error(w, "invalid check-in link", http.StatusNotFound)
		return
	}
	now := time.Now().UTC()
	_ = a.store.SetLastCheckin(now)
	interval, _ := a.store.GetIntervalDays()
	render(w, "checkin.html", map[string]any{
		"Now":      now.Format(time.RFC1123),
		"Deadline": Deadline(now, interval).Format(time.RFC1123),
	})
}

func (a *app) handleDecryptGet(w http.ResponseWriter, r *http.Request) {
	render(w, "decrypt.html", nil)
}

package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

// Store is a thin SQLite wrapper. All timestamps are Unix seconds (UTC).
type Store struct {
	db *sql.DB
}

func OpenStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dataDir, "stillhere.db"))
	if err != nil {
		return nil, err
	}
	// Single connection: keeps SQLite locking simple.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

const schema = `
CREATE TABLE IF NOT EXISTS meta(
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS admin(
	id INTEGER PRIMARY KEY CHECK(id = 1),
	username TEXT NOT NULL,
	password_hash TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions(
	token_hash TEXT PRIMARY KEY,
	csrf_token TEXT NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS contacts(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	email TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS notes(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	bundle TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
`

func (s *Store) migrate() error {
	_, err := s.db.Exec(schema)
	return err
}

// ---- meta ----

func (s *Store) GetMeta(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (s *Store) SetMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// ---- admin ----

func (s *Store) CreateAdmin(username, passwordHash string) error {
	_, err := s.db.Exec(`INSERT INTO admin(id, username, password_hash) VALUES(1, ?, ?)`, username, passwordHash)
	return err
}

// GetAdmin returns username, password hash, and whether an admin exists.
func (s *Store) GetAdmin() (string, string, bool, error) {
	var u, h string
	err := s.db.QueryRow(`SELECT username, password_hash FROM admin WHERE id = 1`).Scan(&u, &h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return u, h, true, nil
}

// ---- sessions ----

func (s *Store) CreateSession(tokenHash, csrfToken string, expiresAt time.Time) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, csrf_token, expires_at) VALUES(?, ?, ?)`,
		tokenHash, csrfToken, expiresAt.Unix())
	return err
}

// GetSession returns the CSRF token and whether the session is valid.
func (s *Store) GetSession(tokenHash string) (string, bool, error) {
	var csrf string
	var exp int64
	err := s.db.QueryRow(`SELECT csrf_token, expires_at FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&csrf, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if time.Now().Unix() > exp {
		return "", false, nil
	}
	return csrf, true, nil
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteExpiredSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, time.Now().Unix())
	return err
}

// ---- contacts ----

type Contact struct {
	ID        int64
	Name      string
	Email     string
	CreatedAt time.Time
}

func (s *Store) ListContacts() ([]Contact, error) {
	rows, err := s.db.Query(`SELECT id, name, email, created_at FROM contacts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Contact
	for rows.Next() {
		var c Contact
		var ts int64
		if err := rows.Scan(&c.ID, &c.Name, &c.Email, &ts); err != nil {
			return nil, err
		}
		c.CreatedAt = time.Unix(ts, 0).UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AddContact(name, email string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO contacts(name, email, created_at) VALUES(?, ?, ?)`,
		name, email, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteContact(id int64) error {
	_, err := s.db.Exec(`DELETE FROM contacts WHERE id = ?`, id)
	return err
}

// ---- handover notes (stored as encrypted bundles; the server never sees plaintext) ----

type Note struct {
	ID        int64
	Title     string
	Bundle    string
	CreatedAt time.Time
}

func (s *Store) ListNotes() ([]Note, error) {
	rows, err := s.db.Query(`SELECT id, title, bundle, created_at FROM notes ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Note
	for rows.Next() {
		var n Note
		var ts int64
		if err := rows.Scan(&n.ID, &n.Title, &n.Bundle, &ts); err != nil {
			return nil, err
		}
		n.CreatedAt = time.Unix(ts, 0).UTC()
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) AddNote(title, bundle string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO notes(title, bundle, created_at) VALUES(?, ?, ?)`,
		title, bundle, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteNote(id int64) error {
	_, err := s.db.Exec(`DELETE FROM notes WHERE id = ?`, id)
	return err
}

// ---- check-in state ----

// GetLastCheckin returns the last check-in time; ok=false if never checked in.
func (s *Store) GetLastCheckin() (time.Time, bool, error) {
	v, ok, err := s.GetMeta("last_checkin")
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	var ts int64
	ts, err = strconv.ParseInt(v, 10, 64)
	if err != nil {
		return time.Time{}, false, err
	}
	return time.Unix(ts, 0).UTC(), true, nil
}

func (s *Store) SetLastCheckin(t time.Time) error {
	return s.SetMeta("last_checkin", formatInt(t.Unix()))
}

func (s *Store) GetIntervalDays() (int, error) {
	v, ok, err := s.GetMeta("interval_days")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 7, nil // default: weekly check-in
	}
	n64, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 7, nil
	}
	n := int(n64)
	if n < 1 {
		return 1, nil
	}
	if n > 365 {
		return 365, nil
	}
	return n, nil
}

func (s *Store) SetIntervalDays(n int) error {
	if n < 1 {
		n = 1
	}
	if n > 365 {
		n = 365
	}
	return s.SetMeta("interval_days", formatInt(int64(n)))
}

func (s *Store) GetOwnerEmail() (string, error) {
	v, _, err := s.GetMeta("owner_email")
	return v, err
}

func (s *Store) SetOwnerEmail(email string) error {
	return s.SetMeta("owner_email", email)
}

// Markers are keyed by the deadline (Unix seconds) they belong to, so a new
// check-in (new deadline) automatically resets them.
func (s *Store) GetMarker(key string) (int64, error) {
	v, ok, err := s.GetMeta(key)
	if err != nil || !ok {
		return 0, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, nil
	}
	return n, nil
}

func (s *Store) SetMarker(key string, deadlineUnix int64) error {
	return s.SetMeta(key, formatInt(deadlineUnix))
}

func (s *Store) GetCheckinToken() (string, bool, error) {
	return s.GetMeta("checkin_token")
}

func (s *Store) SetCheckinToken(token string) error {
	return s.SetMeta("checkin_token", token)
}

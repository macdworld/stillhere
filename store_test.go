package main

import (
	"testing"
	"time"
)

func TestStoreRoundTrip(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer s.Close()

	// meta
	if _, ok, _ := s.GetMeta("missing"); ok {
		t.Fatalf("missing key should report ok=false")
	}
	if err := s.SetMeta("k", "v"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	if v, ok, _ := s.GetMeta("k"); !ok || v != "v" {
		t.Fatalf("GetMeta = %q, %v", v, ok)
	}

	// admin
	if _, _, exists, _ := s.GetAdmin(); exists {
		t.Fatalf("admin should not exist yet")
	}
	if err := s.CreateAdmin("admin", "hash"); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}
	if u, h, exists, _ := s.GetAdmin(); !exists || u != "admin" || h != "hash" {
		t.Fatalf("GetAdmin = %q, %q, %v", u, h, exists)
	}

	// contacts
	id, err := s.AddContact("Alice", "alice@example.com")
	if err != nil {
		t.Fatalf("AddContact: %v", err)
	}
	contacts, err := s.ListContacts()
	if err != nil || len(contacts) != 1 || contacts[0].Name != "Alice" {
		t.Fatalf("ListContacts = %+v, %v", contacts, err)
	}
	if err := s.DeleteContact(id); err != nil {
		t.Fatalf("DeleteContact: %v", err)
	}
	if contacts, _ := s.ListContacts(); len(contacts) != 0 {
		t.Fatalf("contacts should be empty after delete")
	}

	// notes
	bundle, err := EncryptNote("hello", "pass")
	if err != nil {
		t.Fatalf("EncryptNote: %v", err)
	}
	nid, err := s.AddNote("Test", bundle)
	if err != nil {
		t.Fatalf("AddNote: %v", err)
	}
	notes, err := s.ListNotes()
	if err != nil || len(notes) != 1 || notes[0].Bundle != bundle {
		t.Fatalf("ListNotes = %+v, %v", notes, err)
	}
	if err := s.DeleteNote(nid); err != nil {
		t.Fatalf("DeleteNote: %v", err)
	}

	// check-in state + interval
	if _, ok, _ := s.GetLastCheckin(); ok {
		t.Fatalf("no check-in should be recorded yet")
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := s.SetLastCheckin(now); err != nil {
		t.Fatalf("SetLastCheckin: %v", err)
	}
	if got, ok, _ := s.GetLastCheckin(); !ok || !got.Equal(now) {
		t.Fatalf("GetLastCheckin = %v, %v", got, ok)
	}
	if n, _ := s.GetIntervalDays(); n != 7 {
		t.Fatalf("default interval = %d, want 7", n)
	}
	if err := s.SetIntervalDays(30); err != nil {
		t.Fatalf("SetIntervalDays: %v", err)
	}
	if n, _ := s.GetIntervalDays(); n != 30 {
		t.Fatalf("interval = %d, want 30", n)
	}

	// markers
	if m, _ := s.GetMarker("warn3_for"); m != 0 {
		t.Fatalf("marker should start at 0")
	}
	if err := s.SetMarker("warn3_for", 12345); err != nil {
		t.Fatalf("SetMarker: %v", err)
	}
	if m, _ := s.GetMarker("warn3_for"); m != 12345 {
		t.Fatalf("marker = %d", m)
	}
}

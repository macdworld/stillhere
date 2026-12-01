package main

import (
	"testing"
	"time"
)

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func TestDeadline(t *testing.T) {
	last := mustTime("2026-12-01T12:00:00Z")
	if got := Deadline(last, 7); !got.Equal(mustTime("2026-12-08T12:00:00Z")) {
		t.Fatalf("deadline = %v", got)
	}
	if got := Deadline(last, 1); !got.Equal(mustTime("2026-12-02T12:00:00Z")) {
		t.Fatalf("deadline = %v", got)
	}
}

func TestStatusString(t *testing.T) {
	last := mustTime("2026-12-01T12:00:00Z")
	cases := []struct {
		now       string
		interval  int
		triggered int64
		want      string
	}{
		{"2026-12-02T12:00:00Z", 7, 0, "ok"},
		{"2026-12-05T12:00:01Z", 7, 0, "due within 3 days"},
		{"2026-12-07T12:00:01Z", 7, 0, "due within 24 hours"},
		{"2026-12-08T12:00:00Z", 7, 0, "overdue — handover pending"},
		{"2026-12-09T12:00:00Z", 7, mustTime("2026-12-08T12:00:00Z").Unix(), "handover triggered"},
	}
	for _, c := range cases {
		got := StatusString(mustTime(c.now), last, c.interval, c.triggered)
		if got != c.want {
			t.Errorf("StatusString(%s) = %q, want %q", c.now, got, c.want)
		}
	}
	if got := StatusString(mustTime("2026-12-02T12:00:00Z"), time.Time{}, 7, 0); got != "no check-in yet" {
		t.Errorf("zero last check-in = %q", got)
	}
}

func TestDecideCycle(t *testing.T) {
	last := mustTime("2026-12-01T12:00:00Z")
	deadlineUnix := mustTime("2026-12-08T12:00:00Z").Unix()

	// Far from deadline: nothing.
	d := DecideCycle(mustTime("2026-12-02T12:00:00Z"), last, 7, 0, 0, 0)
	if d != (CycleDecision{}) {
		t.Errorf("early: %+v", d)
	}
	// 3-day warning window, not sent yet.
	d = DecideCycle(mustTime("2026-12-05T12:00:01Z"), last, 7, 0, 0, 0)
	if !d.SendWarn3 || d.SendWarn1 || d.Trigger {
		t.Errorf("warn3 window: %+v", d)
	}
	// Warn3 already sent for this deadline: do not resend.
	d = DecideCycle(mustTime("2026-12-05T13:00:00Z"), last, 7, deadlineUnix, 0, 0)
	if d.SendWarn3 {
		t.Errorf("warn3 resent: %+v", d)
	}
	// 1-day warning window: both warn flags may fire (warn3 if missed earlier).
	d = DecideCycle(mustTime("2026-12-07T12:00:01Z"), last, 7, deadlineUnix, 0, 0)
	if !d.SendWarn1 || d.Trigger {
		t.Errorf("warn1 window: %+v", d)
	}
	// Past deadline: trigger, once.
	d = DecideCycle(mustTime("2026-12-08T12:00:01Z"), last, 7, deadlineUnix, deadlineUnix, 0)
	if !d.Trigger {
		t.Errorf("trigger window: %+v", d)
	}
	d = DecideCycle(mustTime("2026-12-09T12:00:00Z"), last, 7, deadlineUnix, deadlineUnix, deadlineUnix)
	if d != (CycleDecision{}) {
		t.Errorf("already triggered, must be quiet: %+v", d)
	}
	// A fresh check-in moves the deadline: old markers no longer match.
	fresh := mustTime("2026-12-08T13:00:00Z")
	d = DecideCycle(mustTime("2026-12-09T12:00:00Z"), fresh, 7, deadlineUnix, deadlineUnix, deadlineUnix)
	if d != (CycleDecision{}) {
		t.Errorf("new cycle after check-in: %+v", d)
	}
	// Degenerate inputs: no crash, no action.
	d = DecideCycle(mustTime("2026-12-09T12:00:00Z"), time.Time{}, 7, 0, 0, 0)
	if d != (CycleDecision{}) {
		t.Errorf("zero last check-in: %+v", d)
	}
	d = DecideCycle(mustTime("2026-12-09T12:00:00Z"), last, 0, 0, 0, 0)
	if d != (CycleDecision{}) {
		t.Errorf("zero interval: %+v", d)
	}
}

// TestSchedulerOnceTriggers exercises the real scheduler pass end to end
// (store + dry-run mailer): a missed deadline triggers the handover exactly
// once, and a fresh check-in starts a new cycle.
func TestSchedulerOnceTriggers(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer s.Close()
	if err := s.CreateAdmin("admin", "hash"); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}
	if err := s.SetOwnerEmail("owner@example.com"); err != nil {
		t.Fatalf("SetOwnerEmail: %v", err)
	}
	if err := s.SetIntervalDays(7); err != nil {
		t.Fatalf("SetIntervalDays: %v", err)
	}
	// Last check-in 10 days ago: deadline (7 days) passed 3 days ago.
	if err := s.SetLastCheckin(time.Now().UTC().Add(-10 * 24 * time.Hour)); err != nil {
		t.Fatalf("SetLastCheckin: %v", err)
	}
	if _, err := s.AddContact("Alice", "alice@example.com"); err != nil {
		t.Fatalf("AddContact: %v", err)
	}
	bundle, err := EncryptNote("shut down the server", "pass")
	if err != nil {
		t.Fatalf("EncryptNote: %v", err)
	}
	if _, err := s.AddNote("Servers", bundle); err != nil {
		t.Fatalf("AddNote: %v", err)
	}

	mailer := &Mailer{Enabled: false} // dry-run: logs instead of sending
	runSchedulerOnce(s, mailer, "http://localhost:8080")

	last, _, _ := s.GetLastCheckin()
	wantDeadline := Deadline(last, 7).Unix()
	if got, _ := s.GetMarker("triggered_for"); got != wantDeadline {
		t.Fatalf("triggered_for = %d, want %d", got, wantDeadline)
	}
	if got, _ := s.GetMarker("warn3_for"); got != wantDeadline {
		t.Fatalf("warn3_for = %d, want %d", got, wantDeadline)
	}
	if got, _ := s.GetMarker("warn1_for"); got != wantDeadline {
		t.Fatalf("warn1_for = %d, want %d", got, wantDeadline)
	}

	// Second pass: must be quiet (no re-trigger).
	runSchedulerOnce(s, mailer, "http://localhost:8080")
	if got, _ := s.GetMarker("triggered_for"); got != wantDeadline {
		t.Fatalf("triggered_for changed on second pass: %d", got)
	}

	// Fresh check-in starts a new cycle: nothing fires.
	if err := s.SetLastCheckin(time.Now().UTC()); err != nil {
		t.Fatalf("SetLastCheckin: %v", err)
	}
	runSchedulerOnce(s, mailer, "http://localhost:8080")
	if got, _ := s.GetMarker("triggered_for"); got != wantDeadline {
		t.Fatalf("triggered_for should stay at old deadline after check-in: %d", got)
	}
}

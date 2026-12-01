package main

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// Deadline is when the next check-in is due.
func Deadline(lastCheckin time.Time, intervalDays int) time.Time {
	return lastCheckin.AddDate(0, 0, intervalDays)
}

// StatusString describes the current state for the dashboard.
func StatusString(now, lastCheckin time.Time, intervalDays int, triggeredFor int64) string {
	if lastCheckin.IsZero() {
		return "no check-in yet"
	}
	deadline := Deadline(lastCheckin, intervalDays)
	switch {
	case !now.Before(deadline):
		if triggeredFor == deadline.Unix() {
			return "handover triggered"
		}
		return "overdue — handover pending"
	case now.After(deadline.Add(-24 * time.Hour)):
		return "due within 24 hours"
	case now.After(deadline.Add(-72 * time.Hour)):
		return "due within 3 days"
	default:
		return "ok"
	}
}

// CycleDecision is the pure, unit-tested core of the scheduler. Markers are
// the deadline (Unix seconds) an action was already taken for; a new check-in
// produces a new deadline, which automatically resets them.
type CycleDecision struct {
	SendWarn3 bool
	SendWarn1 bool
	Trigger   bool
}

func DecideCycle(now, lastCheckin time.Time, intervalDays int, warn3For, warn1For, triggeredFor int64) CycleDecision {
	var d CycleDecision
	if intervalDays <= 0 || lastCheckin.IsZero() {
		return d
	}
	deadline := Deadline(lastCheckin, intervalDays)
	dl := deadline.Unix()
	nowUnix := now.Unix()
	if nowUnix >= dl-3*24*3600 && warn3For != dl {
		d.SendWarn3 = true
	}
	if nowUnix >= dl-24*3600 && warn1For != dl {
		d.SendWarn1 = true
	}
	if nowUnix >= dl && triggeredFor != dl {
		d.Trigger = true
	}
	return d
}

// runScheduler ticks hourly and runs one pass at startup.
func runScheduler(store *Store, mailer *Mailer, baseURL string, stop <-chan struct{}) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	runSchedulerOnce(store, mailer, baseURL)
	for {
		select {
		case <-ticker.C:
			runSchedulerOnce(store, mailer, baseURL)
		case <-stop:
			return
		}
	}
}

func runSchedulerOnce(store *Store, mailer *Mailer, baseURL string) {
	_, _, exists, err := store.GetAdmin()
	if err != nil || !exists {
		return // not set up yet
	}
	last, ok, err := store.GetLastCheckin()
	if err != nil || !ok {
		return
	}
	interval, err := store.GetIntervalDays()
	if err != nil {
		log.Printf("scheduler: interval: %v", err)
		return
	}
	warn3For, _ := store.GetMarker("warn3_for")
	warn1For, _ := store.GetMarker("warn1_for")
	triggeredFor, _ := store.GetMarker("triggered_for")

	now := time.Now().UTC()
	dec := DecideCycle(now, last, interval, warn3For, warn1For, triggeredFor)
	deadline := Deadline(last, interval)
	dl := deadline.Unix()

	ownerEmail, _ := store.GetOwnerEmail()
	if dec.SendWarn3 && ownerEmail != "" {
		subj := "[StillHere] Check-in due in 3 days"
		body := fmt.Sprintf("Hi,\n\nThis is StillHere. Your next check-in is due on %s (UTC).\n"+
			"If you do not check in by then, your handover will be triggered and your trusted contacts will be notified.\n\n"+
			"Check in here: %s\n", deadline.Format(time.RFC1123), baseURL)
		if err := mailer.Send(ownerEmail, subj, body); err != nil {
			log.Printf("scheduler: warn3 email: %v", err)
		} else if err := store.SetMarker("warn3_for", dl); err != nil {
			log.Printf("scheduler: mark warn3: %v", err)
		}
	}
	if dec.SendWarn1 && ownerEmail != "" {
		subj := "[StillHere] Check-in due in 24 hours"
		body := fmt.Sprintf("Hi,\n\nThis is StillHere. Your next check-in is due on %s (UTC) — less than 24 hours away.\n"+
			"If you do not check in by then, your handover will be triggered and your trusted contacts will be notified.\n\n"+
			"Check in here: %s\n", deadline.Format(time.RFC1123), baseURL)
		if err := mailer.Send(ownerEmail, subj, body); err != nil {
			log.Printf("scheduler: warn1 email: %v", err)
		} else if err := store.SetMarker("warn1_for", dl); err != nil {
			log.Printf("scheduler: mark warn1: %v", err)
		}
	}
	if dec.Trigger {
		triggerHandover(store, mailer, baseURL, dl)
	}
}

// triggerHandover emails every trusted contact the encrypted bundles plus
// decryption instructions, then marks this deadline as triggered so it never
// fires twice for the same cycle.
func triggerHandover(store *Store, mailer *Mailer, baseURL string, deadlineUnix int64) {
	contacts, err := store.ListContacts()
	if err != nil {
		log.Printf("handover: list contacts: %v", err)
		return
	}
	notes, err := store.ListNotes()
	if err != nil {
		log.Printf("handover: list notes: %v", err)
		return
	}
	var sb strings.Builder
	sb.WriteString("You are receiving this because the owner of a StillHere instance has not checked in by their deadline, and the handover has been triggered.\n\n")
	sb.WriteString("The handover notes below are ENCRYPTED. The server never had the passphrase and cannot read them.\n")
	sb.WriteString("The owner should have given you the passphrase separately (out of band). To read a note:\n")
	sb.WriteString("1. Open " + strings.TrimSuffix(baseURL, "/") + "/decrypt\n")
	sb.WriteString("2. Paste the encrypted bundle for the note and enter the passphrase.\n")
	sb.WriteString("3. Decryption happens entirely in your browser; nothing is uploaded.\n\n")
	if len(notes) == 0 {
		sb.WriteString("No handover notes were stored.\n")
	} else {
		for _, n := range notes {
			sb.WriteString(fmt.Sprintf("--- Note: %s ---\n%s\n\n", n.Title, n.Bundle))
		}
	}
	body := sb.String()
	for _, c := range contacts {
		if err := mailer.Send(c.Email, "[StillHere] Handover triggered", body); err != nil {
			log.Printf("handover: email to %s: %v", c.Email, err)
		}
	}
	if ownerEmail, _ := store.GetOwnerEmail(); ownerEmail != "" {
		_ = mailer.Send(ownerEmail, "[StillHere] Handover triggered",
			"Your StillHere handover was triggered because no check-in was recorded by the deadline.\n"+
				"If this was a mistake, check in as soon as possible to start a new cycle.\n")
	}
	if err := store.SetMarker("triggered_for", deadlineUnix); err != nil {
		log.Printf("handover: mark triggered: %v", err)
	} else {
		log.Printf("handover triggered for deadline %d; notified %d contact(s)", deadlineUnix, len(contacts))
	}
}

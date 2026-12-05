package filter

import (
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// A code's mail by the AI's word, or by a code word with a code beside it; never a person's, a
// voucher's or a booking's mail.
func TestIsCode(t *testing.T) {
	for _, c := range []struct {
		m    store.Mail
		want bool
	}{
		{store.Mail{Code: true, Subject: "Anmeldung"}, true},
		{store.Mail{Category: "notification", Subject: "Ihr Verifizierungscode: 482 913"}, true},
		{store.Mail{Category: "notification", Subject: "Sign in", Snippet: "Your verification code is 739201. It expires in 10 minutes."}, true},
		{store.Mail{Subject: "Dein Code für die Anmeldung", Snippet: "Code: 5521"}, true},
		{store.Mail{Category: "notification", Subject: "Ihr Verifizierungscode"}, false},                 // no code in it
		{store.Mail{Category: "personal", Subject: "Dein Code: 1234", Snippet: "das Türschloss"}, false}, // a person's
		{store.Mail{Category: "travel", Subject: "Ihr Code 4711 für die Buchung"}, false},
		{store.Mail{Category: "shopping", Subject: "Dein Gutschein", Snippet: "Code SPRING20 – 20 % bis 31.12."}, false},
		{store.Mail{Category: "order", Subject: "Bestellung 302-1234567 versandt"}, false},
	} {
		if got := IsCode(c.m); got != c.want {
			t.Errorf("%q / %q: %v", c.m.Subject, c.m.Snippet, got)
		}
	}
}

// Gone once read and an hour old — not unread, not younger, not flagged, kept or spam.
func TestCodeGone(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	cfg := &config.Config{Accounts: []config.Account{{Name: "Privat", Trash: "Trash"}}}
	code := store.Mail{Account: "Privat", Folder: "INBOX", Code: true, Seen: true, Date: now.Add(-61 * time.Minute)}
	if !CodeGone(cfg, code, now) {
		t.Error("read and an hour old: kept")
	}
	for name, change := range map[string]func(m *store.Mail){
		"unread":   func(m *store.Mail) { m.Seen = false },
		"young":    func(m *store.Mail) { m.Date = now.Add(-30 * time.Minute) },
		"flagged":  func(m *store.Mail) { m.Flagged = true },
		"kept":     func(m *store.Mail) { m.Keep = "Zugangsdaten" },
		"spam":     func(m *store.Mail) { m.Spam = true },
		"in trash": func(m *store.Mail) { m.Folder = "Trash" },
		"no code":  func(m *store.Mail) { m.Code, m.Subject = false, "Hallo" },
	} {
		m := code
		change(&m)
		if CodeGone(cfg, m, now) {
			t.Errorf("%s: gone", name)
		}
	}
}

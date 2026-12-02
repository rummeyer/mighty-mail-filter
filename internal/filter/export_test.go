package filter

import (
	"testing"
	"time"

	"mighty-mail-filter/internal/mailbox"
)

// Where a mail goes in the ZIP: its folder, then date, subject and UID — once only.
func TestEntryName(t *testing.T) {
	taken := map[string]bool{}
	m := mailbox.Exported{Folder: "INBOX/Rechnungen", UID: 7, Subject: "Rechnung: März?", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	if got := entryName(m, taken); got != "INBOX/Rechnungen/2026-03-01 Rechnung-März 7.eml" {
		t.Errorf("name: %q", got)
	}
	if got := entryName(m, taken); got != "INBOX/Rechnungen/2026-03-01 Rechnung-März 7-2.eml" {
		t.Errorf("the same again: %q", got)
	}
	if got := entryName(mailbox.Exported{Folder: "INBOX", UID: 1}, taken); got != "INBOX/undatiert mail 1.eml" {
		t.Errorf("no date, no subject: %q", got)
	}
}

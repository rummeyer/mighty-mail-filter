package filter

import (
	"slices"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// Each mailbox keeps its newest review and digest; the older go once read — not unread, not
// flagged, not another's mail of the same subject, not one in the trash already.
func TestReviewsGone(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{{Name: "Erika", Trash: "Trash"}, {Name: "Max", Trash: "Trash"}},
		Report: config.ReportConfig{From: "filter@example.com"}}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 7, 0, 0, 0, time.Local) }
	own := func(id, account, msgID, subject string, d int, seen bool) store.Mail {
		return store.Mail{ID: id, Account: account, Folder: "INBOX", FromAddr: "Filter@Example.com", MessageID: msgID, Subject: subject, Date: day(d), Seen: seen}
	}
	mails := []store.Mail{
		own("d1", "Erika", "<digest-1@example.com>", "Dein Überblick: 1 persönliche Mail · Erika", 1, true),
		own("d2", "Erika", "", "Dein Überblick: keine persönlichen Mails · Erika", 2, true), // Message-ID not read yet
		own("d3", "Erika", "<digest-3@example.com>", "Dein Überblick: 2 persönliche Mails · Erika", 3, false),
		own("d4", "Erika", "<digest-4@example.com>", "Dein Überblick: 3 Automails · Erika", 4, true), // the newest, read: stays
		own("r1", "Erika", "<review-1@example.com>", "Wochenrückblick 23.11.2026 – 30.11.2026 · Erika", 1, true),
		own("r2", "Erika", "<review-2@example.com>", "Wochenrückblick 30.11.2026 – 07.12.2026 · Erika", 4, false), // the newest review, unread
		own("m1", "Max", "<digest-5@example.com>", "Dein Überblick: 3 Automails · Max", 1, true),
		own("m2", "Max", "<digest-6@example.com>", "Dein Überblick: 1 Automails · Max", 2, true),
	}
	flagged := own("d0", "Erika", "<digest-0@example.com>", "Dein Überblick · Erika", 1, true)
	flagged.Flagged = true
	trashed := own("dt", "Erika", "<digest-9@example.com>", "Dein Überblick · Erika", 9, true)
	trashed.Folder = "Trash" // newer, but in the trash: not the one kept
	stranger := store.Mail{ID: "x", Account: "Erika", FromAddr: "news@shop.example", Subject: "Wochenrückblick vom Shop", Date: day(1), Seen: true}
	other := own("o", "Erika", "<abc@example.com>", "Wochenrückblick", 1, true) // the address, but not ours
	mails = append(mails, flagged, trashed, stranger, other)

	var ids []string
	for _, m := range ReviewsGone(cfg, mails) {
		ids = append(ids, m.ID)
	}
	slices.Sort(ids)
	if want := []string{"d1", "d2", "m1", "r1"}; !slices.Equal(ids, want) {
		t.Errorf("gone %v, want %v", ids, want)
	}
	cfg.Report.From = ""
	if got := ReviewsGone(cfg, mails); len(got) != 0 {
		t.Errorf("no sender set: %d gone", len(got))
	}
}

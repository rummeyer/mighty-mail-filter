package filter

import (
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

const newsMail = `From: Shop News <news@shop.example>
To: me@example.com
Subject: Winter sale
Message-ID: <sale-1@shop.example>
Date: Fri, 27 Nov 2026 08:00:00 +0100
Authentication-Results: mx.example; dkim=pass header.d=shop.example; spf=pass; dmarc=pass
Content-Type: text/plain

All half price.
`

// A mail deleted is kept in the history; undone, it is back in the inbox, and kept there: not
// taken away again by what took it.
func TestUndoADelete(t *testing.T) {
	acc := imapServer(t, newsMail)
	acc.Folders = []string{"INBOX"}
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{acc}
		c.Lists.StaySubscribed = true
		return nil
	})
	st, _ := store.OpenStore(dir)
	h, _ := store.OpenHistory(dir)
	f := &Filter{Cfg: cfg, Store: st, History: h, Log: log.New(io.Discard, "", 0), Wakeup: make(chan struct{}, 1)}
	if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	news := st.All(func(m *store.Mail) bool { return m.FromAddr == "news@shop.example" })
	if len(news) != 1 || news[0].MessageID != "<sale-1@shop.example>" || news[0].Size == 0 || news[0].DMARC != "pass" || news[0].SPF != "pass" {
		t.Fatalf("read: %+v", news)
	}
	if n, _, err := f.DeleteEach(idsOf(news), true, nil); err != nil || n != 1 {
		t.Fatalf("deleted %d: %v", n, err)
	}
	moves := h.Since(time.Time{})
	if len(moves) != 1 || moves[0].Kind != "trash" || moves[0].Why != store.WhyDelete || moves[0].Auto || moves[0].From != "INBOX" || moves[0].To != "Trash" || len(moves[0].Mails) != 1 {
		t.Fatalf("history: %+v", moves)
	}
	back, notFound, err := f.Undo(moves[0].ID, nil)
	if err != nil || back != 1 || notFound != 0 {
		t.Fatalf("undo: %d back, %d not found, %v", back, notFound, err)
	}
	if _, _, err := f.Undo(moves[0].ID, nil); err == nil {
		t.Error("undone twice")
	}
	if mv, _ := h.Get(moves[0].ID); mv.Undone == nil || mv.Back != 1 {
		t.Errorf("not noted as undone: %+v", mv)
	}
	// Read again in the inbox: kept, never an automail to delete.
	if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	again := st.All(func(m *store.Mail) bool { return m.FromAddr == "news@shop.example" && m.Folder == "INBOX" })
	var kept bool
	for _, m := range again {
		kept = kept || m.Keep == store.RestoredKeep
	}
	if !kept {
		t.Errorf("back in the inbox, not kept: %+v", again)
	}
}

// Back from the junk folder, a mail counts as no spam: a sender taught as spam does not take it
// away again.
func TestRestoredFromJunkIsWanted(t *testing.T) {
	st, _ := store.OpenStore(t.TempDir())
	st.Rule("@spam.example", true)
	m := store.Mail{ID: "a", Account: "A", Folder: "Junk", FromAddr: "x@spam.example", Subject: "Hi", Date: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
	st.Restored([]store.Mail{m}, "junk")
	again := m
	again.ID, again.Folder = "b", "INBOX"
	st.Add([]*store.Mail{&again})
	if got, _ := st.Get("b"); got.Marked != "ham" || got.IsSpam() {
		t.Errorf("%+v", got)
	}
}

// The history keeps sixty days, and the moves made, the latest first.
func TestHistoryKeeps(t *testing.T) {
	h, _ := store.OpenHistory(t.TempDir())
	h.Note("A", "INBOX", "Trash", "trash", store.WhyAutomails, []store.Mail{{ID: "1", Snippet: "long text"}})
	h.Note("A", "INBOX", "Junk", "junk", store.WhySpam, nil) // nothing moved: not kept
	h.Moves = append([]store.Move{{ID: 1, At: time.Now().AddDate(0, 0, -store.HistoryDays-1)}}, h.Moves...)
	h.Note("A", "Junk", "INBOX", "inbox", store.WhyHam, []store.Mail{{ID: "2"}})
	moves := h.Since(time.Time{})
	if len(moves) != 2 || moves[0].Why != store.WhyHam || !moves[1].Auto || moves[1].Mails[0].Snippet != "" {
		t.Errorf("%+v", moves)
	}
	again, _ := store.OpenHistory(filepath.Dir(h.Path))
	if len(again.Since(time.Time{})) != 2 {
		t.Error("not kept on disk")
	}
}

func TestLoudestAndBiggest(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{{Name: "A"}}}
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	mails := []store.Mail{
		{ID: "1", Account: "A", Folder: "INBOX", From: "Shop", FromAddr: "news@shop.example", Size: 100, Date: day},
		{ID: "2", Account: "A", Folder: "INBOX", From: "Shop", FromAddr: "deals@mail.shop.example", Size: 300, Seen: true, Date: day.AddDate(0, 0, 1), Unsubscribe: "https://x"},
		{ID: "3", Account: "A", Folder: "INBOX", From: "Anna", FromAddr: "anna@gmail.com", Size: 5000, Date: day},
		{ID: "4", Account: "A", Folder: "Junk", From: "Spam", FromAddr: "a@spam.example", Size: 9000, Date: day},
		{ID: "5", Account: "A", Folder: "Trash", From: "Old", FromAddr: "a@old.example", Size: 99999, Date: day},
	}
	senders := Loudest(cfg, mails, map[string]string{"@shop.example": "ham"}, 10)
	if len(senders) != 2 || senders[0].Key != "@shop.example" || senders[0].Count != 2 || senders[0].Unread != 1 || senders[0].Bytes != 400 ||
		!senders[0].Unsubscribe || senders[0].Taught != "ham" || senders[1].Key != "anna@gmail.com" {
		t.Errorf("senders: %+v", senders)
	}
	big := Biggest(cfg, mails, 3)
	if len(big) != 3 || big[0].ID != "4" || big[1].ID != "3" || big[2].ID != "2" {
		t.Errorf("biggest: %+v", big)
	}
}

// Spam moved on its own is kept by why: a rule, a faked sender, the AI.
func TestSpamWhy(t *testing.T) {
	for _, c := range []struct {
		m    store.Mail
		want string
	}{
		{store.Mail{Marked: "spam"}, store.WhyTaughtSpam},
		{store.Mail{Phish: "dmarc|x.example"}, store.WhyPhish},
		{store.Mail{Phish: "dmarc|x.example", Classified: true, Spam: true}, store.WhyAISpam},
		{store.Mail{Classified: true, Spam: true}, store.WhyAISpam},
	} {
		if got := spamWhy(c.m); got != c.want {
			t.Errorf("%+v: %s, want %s", c.m, got, c.want)
		}
	}
	if !store.ByItself(store.WhyPhish) {
		t.Error("a faked sender moved on its own counts as at a press")
	}
}

package filter

import (
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

// The digest: the automails since the last one by kind, a parcel by its newest mail, coupons with
// their date and those running out soon whenever they came; not personal mail, spam, the junk
// folder, nor what came before.
func TestDigestOf(t *testing.T) {
	now := time.Date(2026, 12, 3, 7, 0, 0, 0, time.Local)
	since := now.Add(-24 * time.Hour)
	at := func(h int) time.Time { return since.Add(time.Duration(h) * time.Hour) }
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	mail := func(id string, set func(m *store.Mail)) *store.Mail {
		m := &store.Mail{ID: id, Account: "Privat", Folder: "INBOX", From: "Sender " + id, Subject: "Subject " + id, Classified: true, Date: at(2)}
		set(m)
		return m
	}
	st.Add([]*store.Mail{
		mail("news", func(m *store.Mail) { m.Category = "newsletter" }),
		mail("listed", func(m *store.Mail) { m.Listed, m.ListedChecked = true, true }),
		mail("ad", func(m *store.Mail) { m.Category = "shopping" }),
		mail("note", func(m *store.Mail) { m.Category = "notification" }),
		mail("sent", func(m *store.Mail) { m.Shipment, m.ShipmentRef, m.Date = "transit", "302-1", at(1) }),
		mail("delivered", func(m *store.Mail) {
			m.Shipment, m.ShipmentRef, m.ShipmentWhat, m.Date = "delivered", "302-1", "Kabel", at(5)
		}),
		mail("coupon", func(m *store.Mail) { m.Coupon, m.CouponWhat, m.CouponExpires = true, "10 %", "2026-12-31" }),
		mail("soon", func(m *store.Mail) {
			m.Coupon, m.CouponWhat, m.CouponExpires, m.Date = true, "5 €", "2026-12-05", now.AddDate(0, -1, 0)
		}),
		mail("friend", func(m *store.Mail) { m.Category = "personal" }),
		mail("spam", func(m *store.Mail) { m.Category, m.Spam = "newsletter", true }),
		mail("old", func(m *store.Mail) { m.Category, m.Date = "newsletter", since.Add(-time.Hour) }),
		mail("invoice", func(m *store.Mail) { m.Category, m.Subject = "order", "Ihre Rechnung 42" }),
		mail("colleague", func(m *store.Mail) {
			m.Category, m.Date, m.Snippet = "work", at(6), "Kannst du mir bis Freitag die Zahlen schicken?"
		}),
		mail("unsorted", func(m *store.Mail) { m.Category = "" }),
		mail("self", func(m *store.Mail) { m.Category, m.FromAddr = "personal", "ME@example.com" }),
	})
	cfg := &config.Config{Accounts: []config.Account{{Name: "Privat", User: "me@example.com"}}}
	d := DigestOf(cfg, st, cfg.Accounts[0], since, now)
	titles := map[string][]string{}
	for _, g := range d.Groups {
		for _, it := range g.Items {
			titles[g.Title] = append(titles[g.Title], strings.TrimPrefix(it.From, "Sender ")+"|"+it.Note)
		}
	}
	want := map[string][]string{
		"Newsletter":         {"listed|", "news|"},
		"Werbung & Angebote": {"ad|"},
		"Benachrichtigungen": {"note|"},
		"Sendungen":          {"delivered|Kabel · zugestellt"},
		"Gutscheine":         {"coupon|10 % · bis 31.12.2026"},
	}
	for title, items := range want {
		got := strings.Join(titles[title], ",")
		if len(items) == 2 {
			if !strings.Contains(got, items[0]) || !strings.Contains(got, items[1]) {
				t.Errorf("%s: %q", title, got)
			}
		} else if got != items[0] {
			t.Errorf("%s: %q, want %q", title, got, items[0])
		}
	}
	if d.Count != 6 || len(d.Expiring) != 1 || d.Expiring[0].Note != "bis 05.12." {
		t.Errorf("count %d, expiring %+v", d.Count, d.Expiring)
	}
	if len(titles["Bestellungen"]) != 0 {
		t.Errorf("an invoice listed: %v", titles["Bestellungen"])
	}
	var people []string
	for _, p := range d.People {
		people = append(people, strings.TrimPrefix(p.From, "Sender "))
	}
	// Someone's mails, the newest first; one's own not; never to be marked read.
	if strings.Join(people, ",") != "colleague,friend,unsorted" && strings.Join(people, ",") != "colleague,unsorted,friend" {
		t.Errorf("people: %v", people)
	}
	if d.People[0].Gist != "Kannst du mir bis Freitag die Zahlen schicken?" {
		t.Errorf("gist without AI: %q", d.People[0].Gist)
	}
	if len(d.Others) != 1 || d.Others[0].Note != "Bestellung" {
		t.Errorf("others: %+v", d.Others)
	}
	if d.subject() != "Dein Überblick: 3 persönliche Mails, 6 Automails · Privat" {
		t.Errorf("subject: %s", d.subject())
	}
	if len(d.mails) != 7 {
		t.Errorf("to be marked read: %d (the parcel's older mail too)", len(d.mails))
	}
	page, err := d.Html()
	if err != nil || !strings.Contains(page, "Dein Überblick · Privat") || !strings.Contains(page, "Gutscheine, die bald ablaufen") {
		t.Errorf("page: %v", err)
	}
	if !strings.Contains(page, "Wer dir geschrieben hat · 3") || !strings.Contains(page, "Weitere Mails · 1") {
		t.Error("page: no people or others")
	}
	if text := d.text(); !strings.Contains(text, "Sendungen · 1") || !strings.Contains(text, "Wer dir geschrieben hat") {
		t.Errorf("text: %s", text)
	}
	if !(Digest{}).Empty() || d.Empty() {
		t.Error("empty")
	}
}

// Marked read: the mails listed, on the server and in the store.
func TestDigestMarksRead(t *testing.T) {
	acc := imapServer(t, couponMail)
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ours := st.All(func(m *store.Mail) bool { return m.Subject == "Gutschein 🎁" })
	if len(ours) != 1 {
		t.Fatalf("%d", len(ours))
	}
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil })
	conf, _ := cfg.Read()
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	f.markRead(conf, Digest{Account: acc.Name, mails: ours})
	if m, _ := st.Get(ours[0].ID); !m.Seen {
		t.Error("not read in the store")
	}
	c, _ := mailbox.Dial(acc)
	defer c.Logout()
	c.Select("INBOX", true)
	crit := imap.NewSearchCriteria()
	crit.WithFlags = []string{imap.SeenFlag}
	// The memory server's own mail comes read already: ours must be among them now.
	uids, _ := c.UidSearch(crit)
	found := false
	for _, u := range uids {
		found = found || u == ours[0].UID
	}
	if !found {
		t.Errorf("not read on the server: %v", uids)
	}
}

// Due once a day at its hour, 7:00 by default.
func TestDigestDue(t *testing.T) {
	var d config.DigestConfig
	if got := d.Due(time.Date(2026, 12, 3, 6, 59, 0, 0, time.Local)); !got.Equal(time.Date(2026, 12, 2, 7, 0, 0, 0, time.Local)) {
		t.Errorf("before 7: %v", got)
	}
	if got := d.Due(time.Date(2026, 12, 3, 7, 0, 0, 0, time.Local)); !got.Equal(time.Date(2026, 12, 3, 7, 0, 0, 0, time.Local)) {
		t.Errorf("at 7: %v", got)
	}
}

// Both mails carry the opt-out: a link at the foot, and the headers a mail program's button uses.
func TestOptOutInMail(t *testing.T) {
	link := "https://mail.example/unsubscribe?a=Erika&k=digest&t=abc"
	d := Digest{Account: "Erika", To: "erika@example.com", Since: time.Now().Add(-24 * time.Hour), Until: time.Now(), OptOut: link}
	page, err := d.Html()
	if err != nil {
		t.Fatal(err)
	}
	msg := string(pageMail("review@example.com", d.To, d.subject(), page, d.text(), "digest", d.OptOut, time.Now()))
	for _, want := range []string{"List-Unsubscribe: <" + link + ">", "List-Unsubscribe-Post: List-Unsubscribe=One-Click"} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(page, "Überblick abbestellen") || !strings.Contains(d.text(), "Überblick abbestellen: "+link) {
		t.Error("no link at the foot")
	}
	if strings.Contains(string(pageMail("r@example.com", d.To, "s", page, "t", "digest", "", time.Now())), "List-Unsubscribe") {
		t.Error("headers without a link")
	}
}

// Without the AI — no key — the digest keeps each mail's beginning and says why.
func TestDigestWithoutAI(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	now := time.Now()
	st.Add([]*store.Mail{{ID: "a", Account: "Privat", Folder: "INBOX", From: "Anna", Subject: "Freitag?", Category: "personal", Classified: true, Date: now.Add(-time.Hour), Snippet: "Hast du Zeit?"}})
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{{Name: "Privat", Host: "h", User: "me@example.com"}}
		return nil
	})
	conf, _ := cfg.Read()
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	d := f.Digest(t.Context(), conf, conf.Accounts[0], now.Add(-24*time.Hour), now)
	if len(d.People) != 1 || d.People[0].Gist != "Hast du Zeit?" || d.NoGist == "" {
		t.Errorf("%+v %q", d.People, d.NoGist)
	}
}

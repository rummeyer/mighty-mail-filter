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

	"github.com/emersion/go-imap"
)

// What runs on its own, on a real (memory) mailbox: spam decided always to the junk folder,
// whatever its age and the settings; what the AI alone took for spam only if set and at most two
// weeks old; expired coupons and old automails to the trash if set — never an invoice, never
// mail that is to stay.
func TestAutoActions(t *testing.T) {
	now := time.Now()
	old, recent := now.AddDate(0, -3, 0), now.AddDate(0, 0, -2)
	setups := []struct {
		name    string
		set     func(m *store.Mail)
		on, off string // where it ends with the settings on, and off
	}{
		{"taught spam, old", func(m *store.Mail) { m.Marked, m.Date = "spam", old }, "Junk", "Junk"},
		{"the AI's spam, recent", func(m *store.Mail) { m.Classified, m.Spam, m.Date = true, true, recent }, "Junk", "INBOX"},
		{"the AI's spam, old", func(m *store.Mail) { m.Classified, m.Spam, m.Date = true, true, old }, "INBOX", "INBOX"},
		{"expired coupon", func(m *store.Mail) {
			m.Classified, m.Coupon, m.CouponExpires, m.Date = true, true, "2020-01-01", recent
		}, "Trash", "INBOX"},
		{"old newsletter", func(m *store.Mail) { m.Classified, m.Category, m.Date = true, "newsletter", old }, "Trash", "INBOX"},
		{"old invoice", func(m *store.Mail) { m.Classified, m.Category, m.Subject, m.Date = true, "order", "Ihre Rechnung", old }, "INBOX", "INBOX"},
		{"recent newsletter", func(m *store.Mail) { m.Classified, m.Category, m.Date = true, "newsletter", recent }, "INBOX", "INBOX"},
	}
	for _, settingsOn := range []bool{true, false} {
		mails := make([]string, len(setups))
		for i := range mails {
			mails[i] = couponMail
		}
		acc := imapServer(t, mails...)
		c, err := mailbox.Dial(acc)
		if err != nil {
			t.Fatal(err)
		}
		c.Create("Junk")
		c.Logout()
		dir := t.TempDir()
		st, _ := store.OpenStore(dir)
		if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
			t.Fatal(err)
		}
		// The mails read, given what the AI and the person made of them; the memory server's own
		// mail (no subject of ours) left as it came.
		read := st.All(func(m *store.Mail) bool { return m.Subject == "Gutschein 🎁" })
		if len(read) != len(setups) {
			t.Fatalf("%d mails read", len(read))
		}
		want := map[string]int{"INBOX": 1} // the memory server's own mail stays
		for i, s := range setups {
			st.Update(read[i].ID, s.set)
			where := s.off
			if settingsOn {
				where = s.on
			}
			want[where]++
		}
		cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
		cfg.Change(func(c *config.Config) error {
			c.Accounts = []config.Account{acc}
			c.Spam.AutoMove, c.Coupons.DeleteExpired, c.Bulk.DeleteOld = settingsOn, settingsOn, settingsOn
			return nil
		})
		conf, _ := cfg.Read()
		f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
		if err := f.autoActions(conf); err != nil {
			t.Fatal(err)
		}
		for _, folder := range []string{"INBOX", "Junk", "Trash"} {
			if n := liveCount(t, acc, folder); n != want[folder] {
				t.Errorf("settings on %v: %s holds %d, want %d", settingsOn, folder, n, want[folder])
			}
		}
	}
}

// liveCount is how many mails a folder holds that are not marked deleted: the memory server has
// no MOVE, so a mail moved stays where it was, marked so, until expunged.
func liveCount(t *testing.T, a config.Account, folder string) int {
	c, err := mailbox.Dial(a)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()
	if _, err := c.Select(folder, true); err != nil {
		t.Fatal(err)
	}
	crit := imap.NewSearchCriteria()
	crit.WithoutFlags = []string{imap.DeletedFlag}
	uids, err := c.UidSearch(crit)
	if err != nil {
		t.Fatal(err)
	}
	return len(uids)
}

// A mail flagged in the mail program is never moved to the trash or the junk folder, whatever
// it is marked; and a sync notes the flag, so lists do not tick it.
func TestFlaggedStays(t *testing.T) {
	acc := imapServer(t, couponMail, couponMail, couponMail)
	c, err := mailbox.Dial(acc)
	if err != nil {
		t.Fatal(err)
	}
	c.Create("Junk")
	c.Select("INBOX", false)
	crit := imap.NewSearchCriteria()
	crit.Header.Add("Subject", "Gutschein")
	ours, _ := c.UidSearch(crit)
	one := new(imap.SeqSet)
	one.AddNum(ours[0])
	if err := c.UidStore(one, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.FlaggedFlag}, nil); err != nil {
		t.Fatal(err)
	}
	c.Logout()
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	read := st.All(func(m *store.Mail) bool { return m.Subject == "Gutschein 🎁" })
	flagged := 0
	for _, m := range read {
		if m.Flagged {
			flagged++
		}
		st.Update(m.ID, func(m *store.Mail) { m.Marked = "spam" })
	}
	if flagged != 1 {
		t.Fatalf("flagged noted: %d", flagged)
	}
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil })
	conf, _ := cfg.Read()
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	if err := f.autoActions(conf); err != nil {
		t.Fatal(err)
	}
	if n := liveCount(t, acc, "Junk"); n != len(read)-1 {
		t.Errorf("junk folder: %d, want %d — the flagged one left out", n, len(read)-1)
	}
	if n := liveCount(t, acc, "INBOX"); n != 2 { // the flagged one and the server's own
		t.Errorf("inbox: %d, want 2", n)
	}
}

// A keep-word keeps a mail out of the automails wherever it stands — the subject or the text —
// and in any case.
func TestKeepWordsAnywhere(t *testing.T) {
	c := &config.Config{}
	for _, m := range []store.Mail{
		{Category: "order", Subject: "Ihr Aufenthalt", Snippet: "Ihre BUCHUNG ist bestätigt"},
		{Category: "order", Subject: "Your LICENSE"},
		{Category: "newsletter", Subject: "Bitmap Books", Snippet: "Your digital content is ready"},
		{Category: "notification", Subject: "Termin bestätigt: Studio Muster - Montag, 14. Dezember"},
		{Category: "notification", Subject: "Your appointment is confirmed"},
	} {
		if c.IsBulk(&m) {
			t.Errorf("kept not: %q / %q", m.Subject, m.Snippet)
		}
	}
	if m := (store.Mail{Category: "newsletter", Subject: "Neu im Shop", Snippet: "Jetzt stöbern"}); !c.IsBulk(&m) {
		t.Error("a plain newsletter kept")
	}
}

// A short keep-word only as a word of its own: "key" keeps a licence key's mail, not a coupon's
// banner named "keys"; a longer one inside joined words too.
func TestKeepWordShort(t *testing.T) {
	c := &config.Config{Bulk: config.BulkConfig{Keep: []string{"key", "Rechnung"}}}
	for _, tc := range []struct {
		m    store.Mail
		kept bool
	}{
		{store.Mail{Subject: "Your key", Snippet: "the product key: ABC-123"}, true},
		{store.Mail{Subject: "Lizenz", Snippet: "Key: ABC-123"}, true},
		{store.Mail{Subject: "Deine Punkte verfallen bald", Snippet: "[keys banner image] Löse deine Punkte ein"}, false},
		{store.Mail{Subject: "Monkey Island Sale"}, false},
		{store.Mail{Subject: "Ihre Handyrechnung"}, true},
	} {
		if got := c.Keeps(&tc.m); got != tc.kept {
			t.Errorf("%q / %q: kept %v, want %v", tc.m.Subject, tc.m.Snippet, got, tc.kept)
		}
	}
}

// A mail wanted by someone's decision leaves the junk folder for the inbox on its own, as spam
// decided goes the other way.
func TestWantedOutOfJunk(t *testing.T) {
	acc := imapServer(t, couponMail)
	c, err := mailbox.Dial(acc)
	if err != nil {
		t.Fatal(err)
	}
	c.Create("Junk")
	c.Select("INBOX", false)
	crit := imap.NewSearchCriteria()
	crit.Header.Add("Subject", "Gutschein")
	ours, _ := c.UidSearch(crit)
	set := new(imap.SeqSet)
	set.AddNum(ours...)
	if err := c.UidMove(set, "Junk"); err != nil {
		// The memory server has no MOVE: copy, then delete.
		c.UidCopy(set, "Junk")
		c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil)
		c.Expunge(nil)
	}
	c.Logout()
	acc.Folders = []string{"INBOX", "Junk"}
	acc.Junk = "Junk"
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	junk := st.All(func(m *store.Mail) bool { return m.Folder == "Junk" })
	if len(junk) != 1 {
		t.Fatalf("in the junk folder: %d", len(junk))
	}
	st.Update(junk[0].ID, func(m *store.Mail) { m.Marked = "ham" })
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil })
	conf, _ := cfg.Read()
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	if err := f.autoActions(conf); err != nil {
		t.Fatal(err)
	}
	if n := liveCount(t, acc, "Junk"); n != 0 {
		t.Errorf("junk folder: %d", n)
	}
	if n := liveCount(t, acc, "INBOX"); n != 2 { // ours and the server's own
		t.Errorf("inbox: %d, want 2", n)
	}
}

// A parcel delivered: the mails of its way to the trash, the last saying delivered and the proof
// of posting kept — none of it with the parcels' tidying switched off.
func TestParcelsDeliveredTidied(t *testing.T) {
	for _, keepAll := range []bool{false, true} {
		acc := imapServer(t, couponMail, couponMail, couponMail)
		dir := t.TempDir()
		st, _ := store.OpenStore(dir)
		if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
			t.Fatal(err)
		}
		read := st.All(func(m *store.Mail) bool { return m.Subject == "Gutschein 🎁" })
		if len(read) != 3 {
			t.Fatalf("%d mails read", len(read))
		}
		day := time.Now().AddDate(0, 0, -3)
		ways := []func(m *store.Mail){
			func(m *store.Mail) { m.Shipment, m.ShipmentRef, m.Date = "transit", "302-1", day },
			func(m *store.Mail) { m.Shipment, m.ShipmentRef, m.Date = "delivered", "302-1", day.Add(time.Hour) },
			func(m *store.Mail) { m.Shipment, m.ShipmentRef, m.Date = "receipt", "302-1", day },
		}
		for i, set := range ways {
			st.Update(read[i].ID, set)
		}
		cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
		cfg.Change(func(c *config.Config) error {
			c.Accounts, c.Parcels.KeepAll = []config.Account{acc}, keepAll
			return nil
		})
		conf, _ := cfg.Read()
		f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
		if err := f.autoActions(conf); err != nil {
			t.Fatal(err)
		}
		trash, inbox := 1, 3 // the way gone; delivered, the proof and the server's own mail stay
		if keepAll {
			trash, inbox = 0, 4
		}
		if n := liveCount(t, acc, "Trash"); n != trash {
			t.Errorf("keep all %v: trash %d, want %d", keepAll, n, trash)
		}
		if n := liveCount(t, acc, "INBOX"); n != inbox {
			t.Errorf("keep all %v: inbox %d, want %d", keepAll, n, inbox)
		}
	}
}

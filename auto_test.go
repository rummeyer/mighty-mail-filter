package main

import (
	"github.com/emersion/go-imap"
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"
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
		set     func(m *Mail)
		on, off string // where it ends with the settings on, and off
	}{
		{"taught spam, old", func(m *Mail) { m.Marked, m.Date = "spam", old }, "Junk", "Junk"},
		{"the AI's spam, recent", func(m *Mail) { m.Classified, m.Spam, m.Date = true, true, recent }, "Junk", "INBOX"},
		{"the AI's spam, old", func(m *Mail) { m.Classified, m.Spam, m.Date = true, true, old }, "INBOX", "INBOX"},
		{"expired coupon", func(m *Mail) { m.Classified, m.Coupon, m.CouponExpires, m.Date = true, true, "2020-01-01", recent }, "Trash", "INBOX"},
		{"old newsletter", func(m *Mail) { m.Classified, m.Category, m.Date = true, "newsletter", old }, "Trash", "INBOX"},
		{"old invoice", func(m *Mail) { m.Classified, m.Category, m.Subject, m.Date = true, "order", "Ihre Rechnung", old }, "INBOX", "INBOX"},
		{"recent newsletter", func(m *Mail) { m.Classified, m.Category, m.Date = true, "newsletter", recent }, "INBOX", "INBOX"},
	}
	for _, settingsOn := range []bool{true, false} {
		mails := make([]string, len(setups))
		for i := range mails {
			mails[i] = couponMail
		}
		acc := imapServer(t, mails...)
		c, err := dial(acc)
		if err != nil {
			t.Fatal(err)
		}
		c.Create("Junk")
		c.Logout()
		dir := t.TempDir()
		st, _ := openStore(dir)
		if _, err := syncAccount(acc, st, time.Time{}); err != nil {
			t.Fatal(err)
		}
		// The mails read, given what the AI and the person made of them; the memory server's own
		// mail (no subject of ours) left as it came.
		read := st.All(func(m *Mail) bool { return m.Subject == "Gutschein 🎁" })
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
		cfg := &configFile{path: filepath.Join(dir, "config.yaml")}
		cfg.change(func(c *Config) error {
			c.Accounts = []Account{acc}
			c.Spam.AutoMove, c.Coupons.DeleteExpired, c.Bulk.DeleteOld = settingsOn, settingsOn, settingsOn
			return nil
		})
		conf, _ := cfg.read()
		f := &Filter{cfg: cfg, store: st, log: log.New(io.Discard, "", 0)}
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
func liveCount(t *testing.T, a Account, folder string) int {
	c, err := dial(a)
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

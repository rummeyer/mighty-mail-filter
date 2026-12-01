package mailbox

import (
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// One's own domain is wanted only when the provider found the mail signed by it: a faked
// "from oneself" stays to be judged.
func TestOwnSigned(t *testing.T) {
	raw := "Authentication-Results: mail.example;\r\n dkim=pass header.d=\"home.example\" header.s=\"s1\";\r\n spf=pass smtp.mailfrom=\"me@home.example\"\r\n" +
		"Authentication-Results: forged; dkim=pass header.d=\"bank.example\"\r\n"
	if got := signedBy([]byte(raw)); len(got) != 1 || got[0] != "home.example" {
		t.Errorf("signed by %v, want home.example from the topmost result only", got)
	}
	if got := signedBy([]byte("Authentication-Results: mail.example; dkim=none; spf=none\r\n")); len(got) != 0 {
		t.Errorf("unsigned: %v", got)
	}
	l := store.Learned{Senders: map[string]string{}, Own: []string{"home.example"}}
	for _, c := range []struct {
		m    store.Mail
		want string
	}{
		{store.Mail{FromAddr: "sarah@home.example", Signed: []string{"home.example"}}, "ham"},
		{store.Mail{FromAddr: "sarah@home.example"}, ""},                                    // not signed: maybe faked
		{store.Mail{FromAddr: "sarah@home.example", Signed: []string{"other.example"}}, ""}, // signed by another
		{store.Mail{FromAddr: "news@shop.example", Signed: []string{"shop.example"}}, ""},   // not one's own
	} {
		if got := l.Verdict(c.m); got != c.want {
			t.Errorf("%+v: %q, want %q", c.m, got, c.want)
		}
	}
	cfg := &config.Config{Accounts: []config.Account{{User: "me@Home.example"}, {User: "x@gmail.com"}, {User: "sarah@home.example"}}}
	if got := cfg.OwnDomains(); len(got) != 1 || got[0] != "home.example" {
		t.Errorf("own domains %v: a mail provider's is no one's own", got)
	}
}

// A mailbox renamed keeps its mails, sorted as they were: read again, none is new.
func TestRenameKeepsSorting(t *testing.T) {
	acc := imapServer(t, couponMail)
	acc.Name, acc.Folders = "old@example.com", []string{"INBOX"}
	st, _ := store.OpenStore(t.TempDir())
	if _, err := SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	all := st.All(func(*store.Mail) bool { return true })
	for _, m := range all {
		st.Update(m.ID, func(mm *store.Mail) { mm.Classified, mm.Category = true, "shopping" })
	}
	st.Rename("old@example.com", "Privat")
	acc.Name = "Privat"
	n, err := SyncAccount(acc, st, time.Time{})
	if err != nil || n != 0 {
		t.Fatalf("read again: %d new, %v", n, err)
	}
	st.Forget(map[string]bool{store.FolderKey("Privat", "INBOX"): true})
	again := st.All(func(*store.Mail) bool { return true })
	if len(again) != len(all) {
		t.Fatalf("%d mails, want %d", len(again), len(all))
	}
	for _, m := range again {
		if m.Account != "Privat" || !m.Classified || m.Category != "shopping" || !strings.HasPrefix(m.ID, "Privat|") {
			t.Errorf("%+v", m)
		}
	}
}

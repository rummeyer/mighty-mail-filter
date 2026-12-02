package filter

import (
	"github.com/emersion/go-imap"

	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

func TestOneClick(t *testing.T) {
	both := "List-Unsubscribe: <mailto:leave@list.example>,\r\n <https://list.example/u?t=1>\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n"
	if got := mailbox.OneClick([]byte(both)); got != "https://list.example/u?t=1" {
		t.Errorf("one click: %q", got)
	}
	// A link to open, no one click: left alone.
	if got := mailbox.OneClick([]byte("List-Unsubscribe: <https://list.example/u>\r\n")); got != "" {
		t.Errorf("without List-Unsubscribe-Post: %q", got)
	}
	// Only a mail to send, or http: left alone.
	for _, h := range []string{
		"List-Unsubscribe: <mailto:leave@list.example>\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n",
		"List-Unsubscribe: <http://list.example/u>\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n",
		"",
	} {
		if got := mailbox.OneClick([]byte(h)); got != "" {
			t.Errorf("%q: %q", h, got)
		}
	}
}

func TestListed(t *testing.T) {
	for raw, want := range map[string]bool{
		"List-Unsubscribe: <mailto:leave@list.example>\r\n": true,
		"List-Id: Acme News <news.acme.example>\r\n":        true,
		"Subject: hi\r\n": false,
		"":                false,
	} {
		if got := mailbox.Listed([]byte(raw)); got != want {
			t.Errorf("%q: %v", raw, got)
		}
	}
}

func TestPublicOnly(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "10.0.1.1:443", "192.168.178.1:443", "[::1]:443", "169.254.1.1:443", "[fd00::1]:443", "0.0.0.0:443"} {
		if mailbox.PublicOnly("tcp", addr, nil) == nil {
			t.Errorf("%s let through", addr)
		}
	}
	if err := mailbox.PublicOnly("tcp", "93.184.215.14:443", nil); err != nil {
		t.Errorf("public: %v", err)
	}
	// The real client refuses a link into the home network.
	if err := mailbox.PostOneClick(context.Background(), "https://127.0.0.1:1/u"); err == nil || !strings.Contains(err.Error(), "not on the internet") {
		t.Errorf("home network: %v", err)
	}
	if err := mailbox.PostOneClick(context.Background(), "http://list.example/u"); err == nil {
		t.Error("http taken")
	}
}

// listServer counts the one clicks it gets: the path, the body, the method.
func listServer(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	old := mailbox.UnsubscribeClient
	mailbox.UnsubscribeClient = srv.Client()
	t.Cleanup(func() { mailbox.UnsubscribeClient = old })
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

func newsletter(link, subject string) string {
	return `From: Acme News <news@acme.example>
To: me@example.com
Subject: ` + subject + `
Date: Fri, 27 Nov 2026 08:00:00 +0100
List-Unsubscribe: <mailto:leave@acme.example>, <` + link + `>
List-Unsubscribe-Post: List-Unsubscribe=One-Click
MIME-Version: 1.0
Content-Type: text/plain; charset=utf-8

This week at Acme.
`
}

// Deleting newsletters leaves their list, once a sender, before they go to the trash; a mail
// offering no one click is only moved.
func TestDeleteUnsubscribes(t *testing.T) {
	srv, got := listServer(t)
	acc := imapServer(t, newsletter(srv.URL+"/u/1", "Week 1"), newsletter(srv.URL+"/u/2", "Week 2"), couponMail)
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	if _, err := mailbox.SyncAccount(acc, st, time.Now().AddDate(-30, 0, 0)); err != nil {
		t.Fatal(err)
	}
	var ids []string
	can := 0
	for _, m := range st.All(nil) {
		ids = append(ids, m.ID)
		if m.Unsubscribe != "" {
			can++
		}
	}
	if can != 2 {
		t.Fatalf("want two mails to unsubscribe from, got %d", can)
	}
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	if err := cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil }); err != nil {
		t.Fatal(err)
	}
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0), Wakeup: make(chan struct{}, 1)}
	n, u, err := f.DeleteEach(ids, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(ids) || u.Left != 1 || u.Failed != 0 || u.Without != len(ids)-2 {
		t.Errorf("moved %d, %+v", n, u)
	}
	if g := got(); len(g) != 1 || !strings.HasPrefix(g[0], "POST /u/") || !strings.HasSuffix(g[0], " List-Unsubscribe=One-Click") {
		t.Errorf("posts: %q", g)
	}
	if l := st.Learned().Unsubscribed; len(l) != 1 || l[0].Addr != "news@acme.example" || l[0].Error != "" {
		t.Errorf("noted: %+v", l)
	}
	// Staying subscribed: spam is moved only — a button "Abmelden" still leaves.
	acc2 := imapServer(t, newsletter(srv.URL+"/u/3", "Week 3"))
	cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{acc2}
		c.Lists.StaySubscribed = true
		return nil
	})
	mailbox.SyncAccount(acc2, st, time.Now().AddDate(-30, 0, 0))
	var more []string
	for _, m := range st.All(func(m *store.Mail) bool { return m.Unsubscribe != "" }) {
		more = append(more, m.ID)
	}
	// (The memory server has no junk folder to move to: only the lists are looked at.)
	if _, _, u, _ := f.MarkSpamEach(more, true, nil, nil); u.Left != 0 || len(got()) != 1 {
		t.Errorf("stay subscribed: %+v %q", u, got())
	}
}

// Mails read before the headers were: read for them on the next sync.
func TestListBackfill(t *testing.T) {
	srv, _ := listServer(t)
	acc := imapServer(t, newsletter(srv.URL+"/u/1", "Week 1"))
	st, _ := store.OpenStore(t.TempDir())
	mailbox.SyncAccount(acc, st, time.Now().AddDate(-30, 0, 0))
	for _, m := range st.All(nil) {
		st.Update(m.ID, func(m *store.Mail) { m.Unsubscribe, m.ListChecked = "", false })
	}
	mailbox.SyncAccount(acc, st, time.Now().AddDate(-30, 0, 0))
	found := st.All(func(m *store.Mail) bool { return m.Unsubscribe != "" })
	if len(found) != 1 || !found[0].ListChecked {
		t.Errorf("backfill: %+v", found)
	}
}

// A newsletter moved into the junk folder in a mail program: learned as spam, and its list left at
// the next fetch — not with the lists to be stayed on.
func TestMovedIntoJunkByHandUnsubscribes(t *testing.T) {
	for _, stay := range []bool{false, true} {
		srv, got := listServer(t)
		acc := imapServer(t, newsletter(srv.URL+"/u/9", "Week 9"))
		acc.Folders, acc.Junk = []string{"INBOX", "Junk"}, "Junk"
		c, err := mailbox.Dial(acc)
		if err != nil {
			t.Fatal(err)
		}
		c.Create("Junk")
		c.Logout()
		dir := t.TempDir()
		st, _ := store.OpenStore(dir)
		if _, err := mailbox.SyncAccount(acc, st, time.Now().AddDate(-30, 0, 0)); err != nil {
			t.Fatal(err)
		}
		// The mail program: the newsletter copied into Junk, gone from the inbox.
		c, _ = mailbox.Dial(acc)
		c.Select("INBOX", false)
		crit := imap.NewSearchCriteria()
		crit.Header.Add("Subject", "Week 9")
		uids, _ := c.UidSearch(crit)
		set := new(imap.SeqSet)
		set.AddNum(uids...)
		if err := c.UidCopy(set, "Junk"); err != nil {
			t.Fatal(err)
		}
		c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil)
		c.Expunge(nil)
		c.Logout()
		if _, err := mailbox.SyncAccount(acc, st, time.Now().AddDate(-30, 0, 0)); err != nil {
			t.Fatal(err)
		}
		cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
		cfg.Change(func(c *config.Config) error {
			c.Accounts, c.Lists.StaySubscribed = []config.Account{acc}, stay
			return nil
		})
		conf, _ := cfg.Read()
		f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0), Wakeup: make(chan struct{}, 1)}
		u := f.movedByHand(conf)
		want := 1
		if stay {
			want = 0
		}
		if u.Left != want || len(got()) != want {
			t.Errorf("stay subscribed %v: left %d, posts %q", stay, u.Left, got())
		}
		if l := st.Learned(); stay == false && len(l.Unsubscribed) != 1 {
			t.Errorf("not noted: %+v", l.Unsubscribed)
		}
	}
}

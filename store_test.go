package main

import (
	"errors"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreTeachAndReload(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mail{ID: mailID("Acme", "INBOX", 1, 7), Account: "Acme", Folder: "INBOX", UIDValidity: 1, UID: 7, From: "Shop", FromAddr: "News@Shop.example", Subject: "Sale", Date: time.Now()}
	st.Add([]*Mail{m})
	if err := st.TeachAll([]Mail{*m}, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Get(m.ID); !got.IsSpam() {
		t.Error("marked spam: want spam")
	}
	if st.Learned().Verdict(Mail{FromAddr: "news@shop.example"}) != "spam" {
		t.Error("sender not learned")
	}
	// Changing one's mind: the example moves to the other kind.
	if err := st.TeachAll([]Mail{*m}, false); err != nil {
		t.Fatal(err)
	}
	again, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	l := again.Learned()
	if len(l.Spam) != 0 || len(l.Ham) != 1 || l.Senders["news@shop.example"] != "ham" {
		t.Errorf("after reload: %+v", l)
	}
	if got, ok := again.Get(m.ID); !ok || got.IsSpam() {
		t.Errorf("mail after reload: %+v", got)
	}
}

func TestNewUIDValidityDropsFolder(t *testing.T) {
	st, _ := openStore(t.TempDir())
	st.SetFolder("Acme", "INBOX", folderState{UIDValidity: 1})
	st.Add([]*Mail{{ID: mailID("Acme", "INBOX", 1, 1), Account: "Acme", Folder: "INBOX", UID: 1}, {ID: mailID("Acme", "Other", 1, 1), Account: "Acme", Folder: "Other", UID: 1}})
	st.SetFolder("Acme", "INBOX", folderState{UIDValidity: 2})
	if all, _, by := st.Count(); all != 1 || by["Acme"][0] != 1 {
		t.Errorf("want only the other folder's mail, got %d", all)
	}
}

func TestExpired(t *testing.T) {
	m := Mail{Coupon: true, CouponExpires: "2026-11-27"}
	day := func(s string) time.Time { d, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local); return d }
	if m.Expired(day("2026-11-27 23:00")) {
		t.Error("valid all of its last day")
	}
	if !m.Expired(day("2026-11-28 00:01")) {
		t.Error("expired the day after")
	}
	if (&Mail{Coupon: true}).Expired(day("2030-01-01 00:00")) {
		t.Error("no date: never expired")
	}
}

// Taught of one mail, its sender's other mails known follow — as not spam, its domain's too; as
// spam, only the address.
func TestTeachSender(t *testing.T) {
	st, _ := openStore(t.TempDir())
	st.Add([]*Mail{
		{ID: "1", FromAddr: "news@shop.example", Spam: true},
		{ID: "2", FromAddr: "News@Shop.example", Spam: true},
		{ID: "3", FromAddr: "other@shop.example", Spam: true},
	})
	m, _ := st.Get("1")
	if err := st.TeachAll([]Mail{m}, false); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"1": false, "2": false, "3": false} {
		if got, _ := st.Get(id); got.IsSpam() != want {
			t.Errorf("%s spam %v, want %v", id, got.IsSpam(), want)
		}
	}
	st.Add([]*Mail{{ID: "4", FromAddr: "a@junk.example"}, {ID: "5", FromAddr: "b@junk.example"}})
	m4, _ := st.Get("4")
	st.TeachAll([]Mail{m4}, true)
	if m5, _ := st.Get("5"); m5.IsSpam() {
		t.Error("spam taught spread to the domain")
	}
}

// Rules for a domain or a name: the real sender always wanted, a look-alike domain not; mails
// known marked at once, and those taught before marked when the store opens.
func TestRules(t *testing.T) {
	for in, want := range map[string]string{"hoster.example": "@hoster.example", "@Hoster.example": "@hoster.example", "Max Muster": "max muster", "<News@Shop.example>": "news@shop.example", " ": ""} {
		if got := ruleKey(in); got != want {
			t.Errorf("ruleKey(%q) = %q, want %q", in, got, want)
		}
	}
	dir := t.TempDir()
	st, _ := openStore(dir)
	mails := []*Mail{
		{ID: "1", From: "HOSTER", FromAddr: "info@news.hoster.example", Spam: true},
		{ID: "2", From: "HOSTER AG", FromAddr: "billing@rechnunghosterlogin.example", Spam: true},
		{ID: "3", From: "ARCADE CORE (via Fanclub)", FromAddr: "bingo@fanclub.example", Spam: true},
		{ID: "4", From: "Fanclub", FromAddr: "bingo@fanclub.example"},
	}
	st.Add(mails)
	if n, err := st.Rule("hoster.example", false); err != nil || n != 1 {
		t.Fatalf("hoster: %d %v", n, err)
	}
	if n, _ := st.Rule("Arcade Core", false); n != 1 {
		t.Errorf("arcade core: %d", n)
	}
	want := map[string]bool{"1": false, "2": true, "3": false, "4": false}
	for id, spam := range want {
		if m, _ := st.Get(id); m.IsSpam() != spam {
			t.Errorf("mail %s: spam %v", id, m.IsSpam())
		}
	}
	// The exact address beats a name; ham beats spam among names and domains.
	st.TeachAll([]Mail{Mail{ID: "x", From: "ARCADE CORE", FromAddr: "jt@spam.example"}}, true)
	if v := st.Learned().Verdict(Mail{From: "ARCADE CORE", FromAddr: "jt@spam.example"}); v != "spam" {
		t.Errorf("address first: %q", v)
	}
	// Read later, sorted before the rule: marked when the store opens.
	st.Add([]*Mail{{ID: "5", From: "Game Store", FromAddr: "noreply@news.hoster.example", Spam: true}})
	st.Save()
	again, _ := openStore(dir)
	if m, _ := again.Get("5"); m.IsSpam() {
		t.Error("not relearned")
	}
}

// An address taught as not spam vouches for its domain — not at a mail provider or a marketplace,
// and never against an address taught as spam.
func TestVouch(t *testing.T) {
	for addr, want := range map[string]string{
		"kundeninformation@emails.bank.example": "bank.example", "a@news.shop.co.uk": "shop.co.uk", "x@gmail.com": "",
		"fa69@members.ebay.de": "", "nobody": "",
	} {
		if got := vouchDomain(addr); got != want {
			t.Errorf("vouchDomain(%q) = %q, want %q", addr, got, want)
		}
	}
	l := Learned{Senders: map[string]string{"kundeninformation@emails.bank.example": "ham", "friend@gmail.com": "ham", "bad@bank.example": "spam"}}
	for _, c := range []struct {
		addr, want string
	}{{"info@bank.example", "ham"}, {"news@ihre.bank.example", "ham"}, {"bad@bank.example", "spam"}, {"stranger@gmail.com", ""}, {"x@bank-login.example", ""}} {
		if got := l.Verdict(Mail{FromAddr: c.addr}); got != c.want {
			t.Errorf("%s: %q, want %q", c.addr, got, c.want)
		}
	}
}

// Moved by hand in a mail program: out of the junk folder is not spam, into it is spam — the
// sender too, and a new mail of the sender marked at once; a move over two fetches counts too.
func TestMovedByHand(t *testing.T) {
	st, _ := openStore(t.TempDir())
	d := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	ham := Mail{ID: "a|Spam|1|1", Account: "a", Folder: "Spam", FromAddr: "news@shop.example", Subject: "Hi", Date: d, Spam: true}
	spam := Mail{ID: "a|INBOX|1|2", Account: "a", Folder: "INBOX", FromAddr: "ads@junk.example", Subject: "Buy", Date: d}
	// Out of the junk folder: gone there this fetch, new in the inbox the next.
	if out, in, _ := st.Moved([]Mail{ham}, nil, nil, nil); out+in != 0 {
		t.Fatal("matched nothing yet")
	}
	back := ham
	back.ID, back.Folder = "a|INBOX|1|9", "INBOX"
	if out, _, err := st.Moved(nil, nil, nil, []Mail{back}); err != nil || out != 1 {
		t.Fatalf("out: %d %v", out, err)
	}
	// Into the junk folder, in one fetch.
	in := spam
	in.ID, in.Folder = "a|Spam|1|10", "Spam"
	if _, n, err := st.Moved(nil, []Mail{spam}, []Mail{in}, nil); err != nil || n != 1 {
		t.Fatalf("in: %d %v", n, err)
	}
	if v := st.Learned().Verdict(Mail{FromAddr: "news@shop.example"}); v != "ham" {
		t.Errorf("rescued sender: %q", v)
	}
	if v := st.Learned().Verdict(Mail{FromAddr: "ads@junk.example"}); v != "spam" {
		t.Errorf("junked sender: %q", v)
	}
	// A new mail of the junked sender: spam the moment it is read.
	st.Add([]*Mail{{ID: "a|INBOX|1|11", FromAddr: "ads@junk.example", Subject: "Buy more"}})
	if m, _ := st.Get("a|INBOX|1|11"); !m.IsSpam() {
		t.Error("new mail of a junked sender not spam")
	}
	// A mail only gone, or only new: nothing learned.
	other := Mail{FromAddr: "x@y.example", Subject: "Z", Date: d}
	if out, n, _ := st.Moved(nil, []Mail{other}, nil, nil); out+n != 0 {
		t.Error("gone alone counted")
	}
}

// A mail older than the window read was not looked for: it stays known, sorted — going back to
// all mail finds nothing new. One within the window and gone from the server is dropped.
func TestKeepOutsideWindow(t *testing.T) {
	st, _ := openStore(t.TempDir())
	now := time.Now()
	st.Add([]*Mail{
		{ID: "old", Account: "a", Folder: "INBOX", UID: 1, Date: now.AddDate(-5, 0, 0), Classified: true, Category: "newsletter"},
		{ID: "new", Account: "a", Folder: "INBOX", UID: 2, Date: now.AddDate(0, 0, -3)},
		{ID: "here", Account: "a", Folder: "INBOX", UID: 3, Date: now.AddDate(0, 0, -1)},
	})
	gone := st.Keep("a", "INBOX", map[uint32]bool{3: true}, now.AddDate(0, 0, -90))
	if len(gone) != 1 || gone[0].ID != "new" {
		t.Fatalf("gone: %+v", gone)
	}
	if m, ok := st.Get("old"); !ok || !m.Classified {
		t.Error("old mail outside the window dropped")
	}
	// All mail: the old one, not on the server, goes now.
	if gone := st.Keep("a", "INBOX", map[uint32]bool{3: true}, time.Time{}); len(gone) != 1 || gone[0].ID != "old" {
		t.Errorf("all mail: %+v", gone)
	}
}

// A mail the filter moves keeps how it was sorted when read in its new folder — after a restart
// too — so the AI is not asked, and paid, twice. A mail never seen comes unsorted.
func TestCarrySorting(t *testing.T) {
	dir := t.TempDir()
	st, _ := openStore(dir)
	d := time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)
	st.Add([]*Mail{{ID: "a|Spam|1|7", Account: "a", Folder: "Spam", FromAddr: "news@shop.example", Subject: "Sale", Date: d,
		Classified: true, Category: "newsletter", Coupon: true, CouponWhat: "10 %", ShipChecked: true, Marked: "ham"}})
	st.MovedAway([]string{"a|Spam|1|7"})
	st.Save()
	again, _ := openStore(dir)
	again.Add([]*Mail{
		{ID: "a|INBOX|1|99", Account: "a", Folder: "INBOX", FromAddr: "news@shop.example", Subject: "Sale", Date: d},
		{ID: "a|INBOX|1|100", Account: "a", Folder: "INBOX", FromAddr: "new@other.example", Subject: "Hello", Date: d},
	})
	if m, _ := again.Get("a|INBOX|1|99"); !m.Classified || m.Category != "newsletter" || !m.Coupon || m.Marked != "ham" || !m.ShipChecked {
		t.Errorf("moved mail lost its sorting: %+v", m)
	}
	if m, _ := again.Get("a|INBOX|1|100"); m.Classified {
		t.Error("a new mail came sorted")
	}
	if len(again.carry) != 0 {
		t.Errorf("carried left over: %d", len(again.carry))
	}
}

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
	l := Learned{Senders: map[string]string{}, Own: []string{"home.example"}}
	for _, c := range []struct {
		m    Mail
		want string
	}{
		{Mail{FromAddr: "sarah@home.example", Signed: []string{"home.example"}}, "ham"},
		{Mail{FromAddr: "sarah@home.example"}, ""},                                    // not signed: maybe faked
		{Mail{FromAddr: "sarah@home.example", Signed: []string{"other.example"}}, ""}, // signed by another
		{Mail{FromAddr: "news@shop.example", Signed: []string{"shop.example"}}, ""},   // not one's own
	} {
		if got := l.Verdict(c.m); got != c.want {
			t.Errorf("%+v: %q, want %q", c.m, got, c.want)
		}
	}
	cfg := &Config{Accounts: []Account{{User: "me@Home.example"}, {User: "x@gmail.com"}, {User: "sarah@home.example"}}}
	if got := cfg.ownDomains(); len(got) != 1 || got[0] != "home.example" {
		t.Errorf("own domains %v: a mail provider's is no one's own", got)
	}
}

// A rule asked for in the chat: proposed with what it fits, made, and forgotten with its marks.
func TestChatRule(t *testing.T) {
	dir := t.TempDir()
	st, _ := openStore(dir)
	st.Add([]*Mail{{ID: "1", FromAddr: "news@shop.example", Spam: true, Classified: true}, {ID: "2", FromAddr: "x@other.example"}})
	f := &Filter{cfg: &configFile{path: filepath.Join(dir, "config.yaml")}, store: st, log: log.New(io.Discard, "", 0)}
	p := f.ruleProposal("shop.example", "ham")
	if p.Problem != "" || p.Rule != "@shop.example" || p.Count != 1 {
		t.Fatalf("proposal: %+v", p)
	}
	if n, _, err := f.DoProposal(p); err != nil || n != 1 {
		t.Fatalf("made: %d %v", n, err)
	}
	if m, _ := st.Get("1"); m.IsSpam() {
		t.Error("still spam")
	}
	if p := f.ruleProposal("nothing.example", "forget"); p.Problem != "no_rule" {
		t.Errorf("forget what is not: %+v", p)
	}
	if n, _, err := f.DoProposal(Proposal{Kind: "rule", Rule: "@shop.example", As: "forget"}); err != nil || n != 1 {
		t.Fatalf("forgotten: %d %v", n, err)
	}
	if m, _ := st.Get("1"); !m.IsSpam() {
		t.Error("the AI's verdict not back")
	}
	data := f.explainData(&Config{}, "shop.example", "")
	if !strings.Contains(data, "news@shop.example") || !strings.Contains(data, "spam") {
		t.Errorf("explain data: %s", data)
	}
}

// One's own domain is never a rule: refused when asked for, not learned from a tick or a move;
// the mail itself is marked all the same.
func TestOwnNeverTaught(t *testing.T) {
	dir := t.TempDir()
	st, _ := openStore(dir)
	st.SetOwn([]string{"home.example"})
	for _, text := range []string{"home.example", "me@home.example", "@mail.home.example"} {
		if _, err := st.Rule(text, true); !errors.Is(err, errOwn) {
			t.Errorf("rule for %q: %v", text, err)
		}
	}
	if _, err := st.Rule("home.example.other", false); err != nil {
		t.Errorf("a domain only named alike: %v", err)
	}
	st.Add([]*Mail{{ID: "1", FromAddr: "scanner@home.example"}, {ID: "2", FromAddr: "news@shop.example"}})
	st.TeachAll([]Mail{{ID: "1", FromAddr: "scanner@home.example"}, {ID: "2", FromAddr: "news@shop.example"}}, true)
	l := st.Learned()
	if _, ok := l.Senders["scanner@home.example"]; ok {
		t.Error("own address learned")
	}
	if l.Senders["news@shop.example"] != "spam" {
		t.Error("other sender not learned")
	}
	if m, _ := st.Get("1"); m.Marked != "spam" {
		t.Errorf("the mail itself not marked: %+v", m)
	}
	f := &Filter{cfg: &configFile{path: filepath.Join(dir, "config.yaml")}, store: st, log: log.New(io.Discard, "", 0)}
	if p := f.ruleProposal("home.example", "spam"); p.Problem != "own_domain" {
		t.Errorf("chat: %+v", p)
	}
}

// The fingerprint changes with what a list shows, and only with it.
func TestFingerprint(t *testing.T) {
	st, _ := openStore(t.TempDir())
	st.Add([]*Mail{{ID: "1", Folder: "INBOX"}, {ID: "2", Folder: "INBOX"}})
	a := st.Fingerprint()
	if st.Fingerprint() != a {
		t.Fatal("not steady")
	}
	st.Update("1", func(m *Mail) { m.Seen = true })
	if st.Fingerprint() != a {
		t.Error("changed with what no list shows")
	}
	st.Update("1", func(m *Mail) { m.Marked = "spam" })
	if st.Fingerprint() == a {
		t.Error("not changed with a mark")
	}
}

// A mailbox renamed keeps its mails, sorted as they were: read again, none is new.
func TestRenameKeepsSorting(t *testing.T) {
	acc := imapServer(t, couponMail)
	acc.Name, acc.Folders = "old@example.com", []string{"INBOX"}
	st, _ := openStore(t.TempDir())
	if _, err := syncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	all := st.All(func(*Mail) bool { return true })
	for _, m := range all {
		st.Update(m.ID, func(mm *Mail) { mm.Classified, mm.Category = true, "shopping" })
	}
	st.Rename("old@example.com", "Privat")
	acc.Name = "Privat"
	n, err := syncAccount(acc, st, time.Time{})
	if err != nil || n != 0 {
		t.Fatalf("read again: %d new, %v", n, err)
	}
	st.Forget(map[string]bool{folderKey("Privat", "INBOX"): true})
	again := st.All(func(*Mail) bool { return true })
	if len(again) != len(all) {
		t.Fatalf("%d mails, want %d", len(again), len(all))
	}
	for _, m := range again {
		if m.Account != "Privat" || !m.Classified || m.Category != "shopping" || !strings.HasPrefix(m.ID, "Privat|") {
			t.Errorf("%+v", m)
		}
	}
}

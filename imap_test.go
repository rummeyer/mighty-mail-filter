package main

import (
	"bytes"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend/memory"
	imapserver "github.com/emersion/go-imap/server"
)

// imapServer is an IMAP server in memory, over TLS: user "username", password "password",
// INBOX with one mail of its own and the ones given, and a Trash.
func imapServer(t *testing.T, mails ...string) Account {
	be := memory.New()
	user, _ := be.Login(nil, "username", "password")
	if err := user.CreateMailbox("Trash"); err != nil {
		t.Fatal(err)
	}
	inbox, _ := user.GetMailbox("INBOX")
	for _, m := range mails {
		if err := inbox.CreateMessage(nil, time.Now(), bytes.NewBufferString(strings.ReplaceAll(m, "\n", "\r\n"))); err != nil {
			t.Fatal(err)
		}
	}
	certs := httptest.NewTLSServer(http.NotFoundHandler())
	tlsCfg := certs.TLS.Clone()
	pool := certs.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	certs.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := imapserver.New(be)
	s.TLSConfig = tlsCfg
	go s.Serve(tlsListener(ln, tlsCfg))
	t.Cleanup(func() { s.Close() })
	old := imapTLS
	imapTLS = certs.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	imapTLS.RootCAs = pool
	imapTLS.ServerName = "example.com"
	t.Cleanup(func() { imapTLS = old })
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	return Account{Name: "Acme", Host: host, Port: p, User: "username", Password: "password"}
}

const couponMail = `From: =?UTF-8?Q?Shop_M=C3=BCller?= <deals@shop.example>
To: me@example.com
Subject: =?UTF-8?B?R3V0c2NoZWluIPCfjoE=?=
Date: Fri, 27 Nov 2026 08:00:00 +0100
MIME-Version: 1.0
Content-Type: multipart/alternative; boundary="b"

--b
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: base64

PGh0bWw+PGJvZHk+PHA+MjAmIzM3OyBSYWJhdHQgbWl0IENvZGUgPGI+V0lOVEVSPC9iPjwvcD48cD5n
w7xsdGlnIGJpcyAzMS4xMi4yMDI2PC9wPjwvYm9keT48L2h0bWw+
--b--
`

func TestSyncAndMove(t *testing.T) {
	acc := imapServer(t, couponMail)
	st, _ := openStore(t.TempDir())
	n, err := syncAccount(acc, st, time.Now().AddDate(-30, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("want 2 new mails, got %d", n)
	}
	var coupon Mail
	for _, m := range st.All(nil) {
		if m.FromAddr == "deals@shop.example" {
			coupon = m
		}
	}
	if coupon.From != "Shop Müller" || coupon.Subject != "Gutschein 🎁" || coupon.Snippet != "20% Rabatt mit Code WINTER\ngültig bis 31.12.2026" {
		t.Fatalf("mail as read: %+v", coupon)
	}
	// All mail, no time limit: the same two, none twice.
	all, _ := openStore(t.TempDir())
	if n, err := syncAccount(acc, all, time.Time{}); err != nil || n != 2 {
		t.Fatalf("all mail: %d %v", n, err)
	}
	// Read again: nothing new.
	if n, err := syncAccount(acc, st, time.Now().AddDate(-30, 0, 0)); err != nil || n != 0 {
		t.Fatalf("again: %d %v", n, err)
	}
	folders, trash, _, err := accountFolders(acc)
	if err != nil || trash != "Trash" || len(folders) != 2 {
		t.Fatalf("folders: %+v %q %v", folders, trash, err)
	}
	if err := moveMailsEach(acc, "INBOX", []uint32{coupon.UID}, trash, nil); err != nil {
		t.Fatal(err)
	}
	acc.Folders = []string{"Trash"}
	if _, err := syncAccount(acc, st, time.Now().AddDate(-30, 0, 0)); err != nil {
		t.Fatal(err)
	}
	inTrash := st.All(func(m *Mail) bool { return m.Folder == "Trash" })
	if len(inTrash) != 1 || inTrash[0].Subject != "Gutschein 🎁" {
		t.Errorf("trash: %+v", inTrash)
	}
	// Without MOVE (the memory server refuses it), the mail stays, marked deleted, not expunged.
	c, _ := dial(acc)
	defer c.Logout()
	c.Select("INBOX", true)
	ch := make(chan *imap.Message, 4)
	set, _ := imap.ParseSeqSet("1:*")
	c.UidFetch(set, []imap.FetchItem{imap.FetchFlags, imap.FetchUid}, ch)
	deleted := 0
	for m := range ch {
		for _, f := range m.Flags {
			if f == imap.DeletedFlag {
				deleted++
			}
		}
	}
	if deleted != 1 {
		t.Errorf("want the moved mail marked deleted in INBOX, got %d", deleted)
	}
	// Read again, the mail marked deleted does not come back.
	acc.Folders = []string{"INBOX"}
	if _, err := syncAccount(acc, st, time.Now().AddDate(-30, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if back := st.All(func(m *Mail) bool { return m.Folder == "INBOX" && m.FromAddr == "deals@shop.example" }); len(back) != 0 {
		t.Errorf("deleted mail read again: %+v", back)
	}
}

func tlsListener(ln net.Listener, cfg *tls.Config) net.Listener { return tls.NewListener(ln, cfg) }

// The trash: counted, then emptied for good.
func TestEmptyTrash(t *testing.T) {
	acc := imapServer(t, couponMail, couponMail)
	st, _ := openStore(t.TempDir())
	if _, err := syncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	var uids []uint32
	for _, m := range st.All(nil) {
		uids = append(uids, m.UID)
	}
	if err := moveMailsEach(acc, "INBOX", uids, "Trash", nil); err != nil {
		t.Fatal(err)
	}
	// The memory server keeps a mail of its own in the inbox: all moved, however many.
	if n, err := folderCount(acc, "Trash"); err != nil || n != len(uids) {
		t.Fatalf("count: %d of %d %v", n, len(uids), err)
	}
	if n, err := emptyFolder(acc, "Trash"); err != nil || n != len(uids) {
		t.Fatalf("emptied: %d %v", n, err)
	}
	if n, _ := folderCount(acc, "Trash"); n != 0 {
		t.Errorf("left: %d", n)
	}
	if n, err := emptyFolder(acc, "Trash"); err != nil || n != 0 {
		t.Errorf("empty again: %d %v", n, err)
	}
}

// Many mails move a portion at a time, each portion told; all arrive.
func TestMoveInPortions(t *testing.T) {
	mails := make([]string, 1200)
	for i := range mails {
		mails[i] = couponMail
	}
	acc := imapServer(t, mails...)
	st, _ := openStore(t.TempDir())
	if _, err := syncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	var uids []uint32
	for _, m := range st.All(nil) {
		uids = append(uids, m.UID)
	}
	var steps []int
	if err := moveMailsEach(acc, "INBOX", uids, "Trash", func(n int) { steps = append(steps, n) }); err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, n := range steps {
		sum += n
	}
	if len(steps) != (len(uids)+movePortion-1)/movePortion || sum != len(uids) {
		t.Errorf("steps %v for %d mails", steps, len(uids))
	}
	if n, _ := folderCount(acc, "Trash"); n != len(uids) {
		t.Errorf("in the trash: %d of %d", n, len(uids))
	}
}

// Connecting lists each folder with how many mails it holds.
func TestFoldersCounted(t *testing.T) {
	acc := imapServer(t, couponMail, couponMail)
	folders, trash, _, err := accountFoldersCounted(acc)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, f := range folders {
		counts[f.Name] = f.Count
	}
	// The memory server keeps a mail of its own in the inbox.
	if counts["INBOX"] < 2 || counts["Trash"] != 0 || trash != "Trash" {
		t.Errorf("counts %v, trash %q", counts, trash)
	}
}

// A folder asked for in the chat: found and counted; the inbox and the trash never deleted, a
// folder with mail not deleted as it is; emptied into the inbox and deleted, once confirmed.
func TestFolderProposal(t *testing.T) {
	acc := imapServer(t, couponMail, couponMail)
	c, err := dial(acc)
	if err != nil {
		t.Fatal(err)
	}
	c.Create("Old")
	c.Select("INBOX", false)
	all := new(imap.SeqSet)
	all.AddRange(1, 0)
	if err := c.Copy(all, "Old"); err != nil { // the memory server has no MOVE
		t.Fatal(err)
	}
	c.Store(all, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil)
	c.Expunge(nil)
	c.Logout()
	dir := t.TempDir()
	cfg := &configFile{path: filepath.Join(dir, "config.yaml")}
	cfg.change(func(cc *Config) error {
		cc.Accounts = []Account{{Name: acc.Name, Host: acc.Host, Port: acc.Port, User: acc.User, Password: acc.Password, Folders: []string{"INBOX", "Old"}}}
		return nil
	})
	st, _ := openStore(dir)
	f := &Filter{cfg: cfg, store: st, log: log.New(io.Discard, "", 0)}
	conf, _ := cfg.read()
	if p := f.folderProposal(conf, "", "", "inbox", "delete", ""); p.Problem != "protected" {
		t.Errorf("inbox: %+v", p)
	}
	if p := f.folderProposal(conf, "", "", "Trash", "delete", ""); p.Problem != "protected" {
		t.Errorf("trash: %+v", p)
	}
	if p := f.folderProposal(conf, "", "", "nowhere", "delete", ""); p.Problem != "not_found" {
		t.Errorf("missing: %+v", p)
	}
	if p := f.folderProposal(conf, "", "", "old", "delete", ""); p.Problem != "not_empty" || p.Count < 2 {
		t.Errorf("full, deleted as it is: %+v", p)
	}
	p := f.folderProposal(conf, "", "", "old", "move_all_delete", "")
	if p.Problem != "" || p.Folder != "Old" || p.Target != "INBOX" || p.Count < 2 {
		t.Fatalf("proposal: %+v", p)
	}
	if _, _, err := f.DoProposal(p); err != nil {
		t.Fatal(err)
	}
	for f.Work().Active {
		time.Sleep(10 * time.Millisecond)
	}
	if w := f.Work(); w.Error != "" {
		t.Fatalf("work: %+v", w)
	}
	if n, err := folderCount(acc, "Old"); err == nil {
		t.Errorf("Old still there, %d mail(s)", n)
	}
	if n, _ := folderCount(acc, "INBOX"); n != p.Count {
		t.Errorf("inbox holds %d, want %d", n, p.Count)
	}
	if conf, _ := cfg.read(); slices.Contains(conf.Accounts[0].Folders, "Old") {
		t.Error("the folder deleted is still read")
	}
}

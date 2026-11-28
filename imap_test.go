package main

import (
	"bytes"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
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
	if err := moveMails(acc, "INBOX", []uint32{coupon.UID}, trash); err != nil {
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
	if err := moveMails(acc, "INBOX", uids, "Trash"); err != nil {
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

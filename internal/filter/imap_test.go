package filter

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

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend/memory"
	imapserver "github.com/emersion/go-imap/server"
)

// imapServer is an IMAP server in memory, over TLS: user "username", password "password",
// INBOX with one mail of its own and the ones given, and a Trash.
func imapServer(t *testing.T, mails ...string) config.Account {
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
	old := mailbox.ImapTLS
	mailbox.ImapTLS = certs.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	mailbox.ImapTLS.RootCAs = pool
	mailbox.ImapTLS.ServerName = "example.com"
	t.Cleanup(func() { mailbox.ImapTLS = old })
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	return config.Account{Name: "Acme", Host: host, Port: p, User: "username", Password: "password"}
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

func tlsListener(ln net.Listener, cfg *tls.Config) net.Listener { return tls.NewListener(ln, cfg) }

// A folder asked for in the chat: found and counted; the inbox and the trash never deleted, a
// folder with mail not deleted as it is; emptied into the inbox and deleted, once confirmed.
func TestFolderProposal(t *testing.T) {
	acc := imapServer(t, couponMail, couponMail)
	c, err := mailbox.Dial(acc)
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
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(cc *config.Config) error {
		cc.Accounts = []config.Account{{Name: acc.Name, Host: acc.Host, Port: acc.Port, User: acc.User, Password: acc.Password, Folders: []string{"INBOX", "Old"}}}
		return nil
	})
	st, _ := store.OpenStore(dir)
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	conf, _ := cfg.Read()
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
	if n, err := mailbox.FolderCount(acc, "Old"); err == nil {
		t.Errorf("Old still there, %d mail(s)", n)
	}
	if n, _ := mailbox.FolderCount(acc, "INBOX"); n != p.Count {
		t.Errorf("inbox holds %d, want %d", n, p.Count)
	}
	if conf, _ := cfg.Read(); slices.Contains(conf.Accounts[0].Folders, "Old") {
		t.Error("the folder deleted is still read")
	}
}

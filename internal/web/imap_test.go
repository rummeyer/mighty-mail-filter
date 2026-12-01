package web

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

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"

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

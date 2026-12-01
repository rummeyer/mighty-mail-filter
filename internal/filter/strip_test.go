package filter

import (
	"bytes"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"

	"github.com/emersion/go-imap"
)

const invoiceMail = `From: Hostly <billing@hostly.example>
To: me@example.com
Subject: Your invoice
Message-ID: <inv-7@hostly.example>
Date: Fri, 27 Nov 2026 08:00:00 +0100
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="outer"

This is a multi-part message.
--outer
Content-Type: multipart/alternative; boundary="inner"

--inner
Content-Type: text/plain; charset=utf-8

Your invoice is attached.
--inner
Content-Type: text/html; charset=utf-8

<p>Your invoice is attached.</p>
--inner--
--outer
Content-Type: application/pdf; name="invoice.pdf"
Content-Disposition: attachment; filename="=?UTF-8?Q?Rechnung_M=C3=A4rz.pdf?="
Content-Transfer-Encoding: base64

JVBERi0xLjQKJcfsj6IKMSAwIG9iago8PC9UeXBlL0NhdGFsb2c+PgplbmRvYmoKJVBERi0xLjQK
JVBERi0xLjQKJcfsj6IKMSAwIG9iago8PC9UeXBlL0NhdGFsb2c+PgplbmRvYmoKJVBERi0xLjQK
--outer
Content-Type: image/png
Content-ID: <logo>
Content-Transfer-Encoding: base64

iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA
--outer--
epilogue
`

func TestStripAttachments(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	raw := []byte(strings.ReplaceAll(invoiceMail, "\n", "\r\n"))
	out, removed, err := mailbox.StripAttachments(raw, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 || removed[0].Name != "Rechnung März.pdf" || removed[0].Type != "application/pdf" || removed[1].Type != "image/png" {
		t.Fatalf("removed: %+v", removed)
	}
	s := string(out)
	for _, want := range []string{
		mailbox.StrippedHeader + ": attachments removed",
		"Subject: Your invoice\r\n",
		"This is a multi-part message.\r\n--outer\r\n",
		"--inner\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nYour invoice is attached.\r\n--inner\r\n",
		"<p>Your invoice is attached.</p>\r\n--inner--\r\n--outer\r\n",
		"[Anhang entfernt am 01.12.2026 von mighty-mail-filter: Rechnung März.pdf, ",
		"\r\n--outer--\r\nepilogue\r\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "JVBER") || strings.Contains(s, "iVBOR") || len(out) >= len(raw) {
		t.Errorf("attachments still there:\n%s", s)
	}
	// Taken out once, there is nothing more to take.
	if again, more, _ := mailbox.StripAttachments(out, now); len(more) != 0 || !bytes.Equal(again, out) {
		t.Errorf("stripped twice: %+v", more)
	}
}

func TestStripLeavesAlone(t *testing.T) {
	now := time.Now()
	plain := []byte("From: a@b.example\nSubject: hi\nContent-Type: text/plain\n\nhello\n")
	if out, removed, err := mailbox.StripAttachments(plain, now); err != nil || len(removed) != 0 || !bytes.Equal(out, plain) {
		t.Errorf("plain mail changed: %q %v", out, err)
	}
	alt := []byte(couponMail)
	if out, removed, err := mailbox.StripAttachments(alt, now); err != nil || len(removed) != 0 || !bytes.Equal(out, alt) {
		t.Errorf("text-only mail changed: %v", err)
	}
	signed := []byte("From: a@b.example\nContent-Type: multipart/signed; boundary=s; protocol=\"application/pkcs7-signature\"\n\n--s\nContent-Type: text/plain\n\nhi\n--s\nContent-Type: application/pkcs7-signature\n\nxxxx\n--s--\n")
	if _, _, err := mailbox.StripAttachments(signed, now); err != mailbox.ErrSigned {
		t.Errorf("signed mail: %v", err)
	}
}

// Attachments removed over IMAP: the mail without them in the inbox, the one with them in the
// trash; undone, the one with them back and the one without in the trash.
func TestStripAndUndo(t *testing.T) {
	acc := imapServer(t, invoiceMail)
	acc.Folders = []string{"INBOX"}
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil })
	st, _ := store.OpenStore(dir)
	h, _ := store.OpenHistory(dir)
	f := &Filter{Cfg: cfg, Store: st, History: h, Log: log.New(io.Discard, "", 0), Wakeup: make(chan struct{}, 1)}
	if _, err := mailbox.SyncAccount(acc, st, time.Time{}); err != nil {
		t.Fatal(err)
	}
	inv := st.All(func(m *store.Mail) bool { return m.FromAddr == "billing@hostly.example" })
	if len(inv) != 1 {
		t.Fatalf("read: %+v", inv)
	}
	res, err := f.StripEach(idsOf(inv), nil)
	if err != nil || res.Done != 1 || res.Freed <= 0 {
		t.Fatalf("stripped: %+v, %v", res, err)
	}
	if got := bodiesIn(t, acc, "INBOX", "hostly"); len(got) != 1 || !strings.Contains(got[0], "Anhang entfernt") || strings.Contains(got[0], "JVBER") {
		t.Fatalf("inbox: %q", got)
	}
	if got := bodiesIn(t, acc, "Trash", "hostly"); len(got) != 1 || !strings.Contains(got[0], "JVBER") {
		t.Fatalf("trash: %q", got)
	}
	moves := h.Since(time.Time{})
	if len(moves) != 1 || moves[0].Why != store.WhyAttachments {
		t.Fatalf("history: %+v", moves)
	}
	if back, _, err := f.Undo(moves[0].ID, nil); err != nil || back != 1 {
		t.Fatalf("undo: %d, %v", back, err)
	}
	if got := bodiesIn(t, acc, "INBOX", "hostly"); len(got) != 1 || !strings.Contains(got[0], "JVBER") {
		t.Errorf("inbox after undo: %q", got)
	}
	if got := bodiesIn(t, acc, "Trash", "hostly"); len(got) != 1 || !strings.Contains(got[0], "Anhang entfernt") {
		t.Errorf("trash after undo: %q", got)
	}
}

// bodiesIn are the mails of a folder holding text, not marked deleted, as they are.
func bodiesIn(t *testing.T, a config.Account, folder, text string) []string {
	t.Helper()
	c, err := mailbox.Dial(a)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()
	if _, err := c.Select(folder, true); err != nil {
		t.Fatal(err)
	}
	crit := imap.NewSearchCriteria()
	crit.Body = []string{text}
	crit.WithoutFlags = []string{imap.DeletedFlag}
	uids, err := c.UidSearch(crit)
	if err != nil || len(uids) == 0 {
		crit.Body = nil
		crit.Header.Add("From", text)
		if uids, err = c.UidSearch(crit); err != nil || len(uids) == 0 {
			return nil
		}
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	section := &imap.BodySectionName{Peek: true}
	msgs := make(chan *imap.Message, len(uids))
	if err := c.UidFetch(set, []imap.FetchItem{section.FetchItem()}, msgs); err != nil {
		t.Fatal(err)
	}
	var out []string
	for m := range msgs {
		b, _ := io.ReadAll(m.GetBody(section))
		out = append(out, string(b))
	}
	return out
}

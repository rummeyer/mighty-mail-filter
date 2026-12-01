package filter

import (
	"bufio"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

func TestReviewDue(t *testing.T) {
	monday, eight := 1, 8
	r := config.ReportConfig{Weekday: &monday, Hour: &eight}
	at := func(s string) time.Time { t, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local); return t }
	cases := map[string]string{
		"2026-11-30 07:59": "2026-11-23 08:00", // Monday, before eight: last week's
		"2026-11-30 08:00": "2026-11-30 08:00",
		"2026-12-03 12:00": "2026-11-30 08:00",
	}
	for now, want := range cases {
		if got := r.Due(at(now)); !got.Equal(at(want)) {
			t.Errorf("%s: %s, want %s", now, got, want)
		}
	}
	if d := (config.ReportConfig{}).Day(); d != time.Monday || (config.ReportConfig{}).AtHour() != 8 || (config.ReportConfig{}).SMTPPort() != 465 {
		t.Error("defaults")
	}
}

// A mailbox's week: what came, what went where — the filter's own counted apart, undone ones
// not — faked senders, the loudest; another mailbox's not.
func TestWeek(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	h, _ := store.OpenHistory(dir)
	until := time.Now().Add(time.Minute) // after the moves noted below
	day := until.AddDate(0, 0, -2)
	st.Add([]*store.Mail{
		{ID: "1", Account: "A", Folder: "INBOX", From: "Shop", FromAddr: "news@shop.example", Date: day, Size: 2000},
		{ID: "2", Account: "A", Folder: "INBOX", From: "Shop", FromAddr: "news@shop.example", Date: day, Size: 1000},
		{ID: "3", Account: "A", Folder: "INBOX", From: "Bank", FromAddr: "x@bank.example", Date: day, Phish: "dmarc|bank.example", HeadChecked: true, DMARC: "fail"},
		{ID: "4", Account: "A", Folder: "INBOX", From: "Old", FromAddr: "o@old.example", Date: day.AddDate(0, 0, -30)},
		{ID: "5", Account: "B", Folder: "INBOX", From: "Other", FromAddr: "o@other.example", Date: day},
	})
	h.Note("A", "INBOX", "Junk", "junk", store.WhyAISpam, []store.Mail{{ID: "j1", Date: day}, {ID: "j2", Date: day}})
	h.Note("A", "INBOX", "Trash", "trash", store.WhyDelete, []store.Mail{{ID: "t1", Date: day}})
	h.Note("B", "INBOX", "Trash", "trash", store.WhyDelete, []store.Mail{{ID: "t2", Date: day}})
	h.Note("A", "Junk", "INBOX", "inbox", store.WhyHam, []store.Mail{{ID: "i1", Date: day}})
	cfg := &config.Config{Accounts: []config.Account{{Name: "A", User: "a@example.com"}, {Name: "B", User: "b@example.com"}}}
	w := WeekOf(cfg, st, h, cfg.Accounts[0], until)
	if w.Arrived != 4 || w.ToJunk != 2 || w.ToJunkBy != 2 || w.ToTrash != 1 || w.ToTrashBy != 0 || w.ToInbox != 1 ||
		len(w.Phish) != 1 || w.Waiting != 1 || len(w.Senders) == 0 || w.Senders[0].Key != "@shop.example" || w.Senders[0].Count != 2 {
		t.Errorf("%+v", w)
	}
}

// The review as a mail: plain text and HTML with the logo in it, its subject in UTF-8.
func TestReviewMessage(t *testing.T) {
	w := Week{Account: "Privat", To: "me@example.com", From: time.Date(2026, 11, 23, 8, 0, 0, 0, time.Local), Until: time.Date(2026, 11, 30, 8, 0, 0, 0, time.Local),
		Arrived: 1234, ToJunk: 12, ToJunkBy: 10, Phish: []store.Mail{{From: "Bank", FromAddr: "x@bank.example", Subject: "Konto <gesperrt>", Phish: "dmarc|bank.example"}},
		Senders: []Sender{{Key: "@shop.example", Name: "Shop", Count: 40}}, Big: []store.Mail{{From: "Anna", Subject: "Fotos", Size: 12_300_000}}, Budget: 5, Link: "http://pi.local:8596"}
	raw, err := w.message("filter@example.com", time.Monday, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if subject != "Wochenrückblick 23.11.2026 – 30.11.2026 · Privat" || msg.Header.Get("To") != "<me@example.com>" || !strings.Contains(msg.Header.Get("From"), "filter@example.com") {
		t.Errorf("headers: %q %v", subject, msg.Header)
	}
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	parts := multipart.NewReader(msg.Body, params["boundary"])
	text, _ := parts.NextPart()
	body, _ := io.ReadAll(text)
	if !strings.Contains(string(body), "1.234") {
		t.Errorf("text: %s", body)
	}
	related, _ := parts.NextPart()
	_, rp, _ := mime.ParseMediaType(related.Header.Get("Content-Type"))
	inner := multipart.NewReader(related, rp["boundary"])
	html, _ := inner.NextPart()
	page, _ := io.ReadAll(html)
	for _, want := range []string{"cid:logo", "1.234", "Konto &lt;gesperrt&gt;", "DMARC-Prüfung", "@shop.example", "12,3 MB", "http://pi.local:8596", "Montag"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	logo, _ := inner.NextPart()
	if logo.Header.Get("Content-Id") != "<logo>" {
		t.Errorf("logo: %v", logo.Header)
	}
}

// Never the password without encryption: a server without STARTTLS gets none.
func TestSendMailRefusesPlainText(t *testing.T) {
	if err := sendMail(config.ReportConfig{}, "me@example.com", nil); err == nil {
		t.Error("sent without a sender set up")
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		io.WriteString(c, "220 fake\r\n")
		var seen strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			seen.WriteString(line)
			switch {
			case strings.HasPrefix(line, "EHLO"):
				io.WriteString(c, "250-fake\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(line, "QUIT"):
				io.WriteString(c, "221 bye\r\n")
				got <- seen.String()
				return
			default:
				io.WriteString(c, "250 ok\r\n")
			}
		}
		got <- seen.String()
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	p := 0
	for _, ch := range port {
		p = p*10 + int(ch-'0')
	}
	err := sendMail(config.ReportConfig{From: "f@example.com", Host: "127.0.0.1", Port: p, Password: "secret"}, "me@example.com", []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("err: %v", err)
	}
	select {
	case seen := <-got:
		if strings.Contains(seen, "AUTH") {
			t.Errorf("the password was offered: %s", seen)
		}
	case <-time.After(5 * time.Second):
	}
}

func TestThousandsAndSizes(t *testing.T) {
	if thousands(1234567) != "1.234.567" || thousands(12) != "12" || mailbox.SizeText(12_300_000) != "12,3 MB" || mailbox.SizeText(400) != "1 KB" {
		t.Error(thousands(1234567), mailbox.SizeText(12_300_000), mailbox.SizeText(400))
	}
}

// A mailbox unticked for the review gets none; one not set, as before, gets it.
func TestReviewTicked(t *testing.T) {
	no := false
	cfg := &config.Config{Accounts: []config.Account{
		{Name: "A", User: "a@example.com"},
		{Name: "B", User: "b@example.com", Review: &no},
		{Name: "C", User: "not-an-address"},
	}}
	got := Reviewable(cfg)
	if len(got) != 1 || got[0].Name != "A" {
		t.Errorf("%+v", got)
	}
}

// The footer links the page: the address set, else this machine's on the home network.
func TestHomeLink(t *testing.T) {
	if got := home(&config.Config{Report: config.ReportConfig{Link: "http://pi.local:8596"}}); got != "http://pi.local:8596" {
		t.Errorf("set: %q", got)
	}
	got := home(&config.Config{Web: config.WebConfig{Listen: ":9000"}})
	if !strings.HasPrefix(got, "http://") || !strings.HasSuffix(got, ".local:9000") {
		t.Errorf("own: %q", got)
	}
}

// The subject, the page and the text say the same span.
func TestReviewSpanAlike(t *testing.T) {
	w := Week{Account: "Privat", From: time.Date(2026, 11, 24, 8, 0, 0, 0, time.Local), Until: time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)}
	const span = "24.11.2026 – 01.12.2026"
	page, err := w.Html(time.Monday)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.subject(), span) || !strings.Contains(page, span) || !strings.Contains(w.text(), span) {
		t.Errorf("subject %q", w.subject())
	}
}

// Send now to one mailbox: none else, and none at all if that one gets no review.
func TestSendReviewsToOne(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{{Name: "A", Host: "h", User: "a@example.com"}}
		return nil
	})
	f := &Filter{Cfg: cfg, Log: log.New(io.Discard, "", 0)}
	if n, err := f.SendReviewsTo(time.Now(), "B"); n != 0 || err == nil || !strings.Contains(err.Error(), "B gets no weekly review") {
		t.Errorf("%d %v", n, err)
	}
}

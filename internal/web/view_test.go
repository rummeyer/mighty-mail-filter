package web

import (
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
)

const plainMail = `From: Anna <anna@acme.example>
To: me@example.com
Subject: Lunch
Date: Fri, 27 Nov 2026 09:00:00 +0100
Content-Type: text/plain; charset=utf-8

Tomorrow at <noon>?
`

// An opened mail: its HTML as written, in a frame that runs and loads nothing; a plain one as text.
func TestViewMail(t *testing.T) {
	acc := imapServer(t, couponMail, plainMail)
	s := testServer(t)
	h := s.Routes()
	if err := s.cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := mailbox.SyncAccount(acc, s.store, time.Now().AddDate(-30, 0, 0)); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, m := range s.store.All(nil) {
		ids[m.FromAddr] = m.ID
	}
	w := do(h, "GET", "/api/mails/view?id="+ids["deals@shop.example"], "", "127.0.0.1:1")
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<b>WINTER</b>") || !strings.Contains(w.Body.String(), `<base target="_blank">`) {
		t.Errorf("html: %d %s", w.Code, w.Body)
	}
	for _, want := range []string{"sandbox", "default-src 'none'", "img-src data:", "frame-ancestors 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("policy without %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "script-src") || strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("policy: %s", csp)
	}
	w = do(h, "GET", "/api/mails/view?id="+ids["anna@acme.example"], "", "127.0.0.1:1")
	if !strings.Contains(w.Body.String(), "<pre") || !strings.Contains(w.Body.String(), "Tomorrow at &lt;noon&gt;?") {
		t.Errorf("plain: %s", w.Body)
	}
	if w := do(h, "GET", "/api/mails/view?id=nope&lang=en", "", "127.0.0.1:1"); w.Code != 404 || !strings.Contains(w.Body.String(), "This mail is gone.") {
		t.Errorf("gone: %d %s", w.Code, w.Body)
	}
	// Behind the login like the rest.
	config.SetPassword(s.cfg, testPassword)
	if w := do(h, "GET", "/api/mails/view?id="+ids["anna@acme.example"], "", "127.0.0.1:1"); w.Code != 401 {
		t.Errorf("without login: %d", w.Code)
	}
}

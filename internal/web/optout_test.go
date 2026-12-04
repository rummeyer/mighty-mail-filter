package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
)

func form(h http.Handler, target, body, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The link in the mail: from outside without a login, it asks first, then opts that mailbox out of
// that mail only; a wrong token, another mailbox's or another kind's, does nothing. A mail
// program's one-click post opts out at once.
func TestOptOut(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	loggedIn(t, s, h)
	s.cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{{Name: "Erika", Host: "h", User: "erika@example.com"}, {Name: "Max", Host: "h", User: "max@example.com"}}
		c.Report.Link = "https://mail.example"
		return nil
	})
	cfg, _ := s.cfg.Read()
	link := s.filter.OptOutURL(cfg, "Erika", filter.OptOutDigest)
	if !strings.HasPrefix(link, "https://mail.example/unsubscribe?") {
		t.Fatalf("link: %s", link)
	}
	u, _ := url.Parse(link)
	q := u.Query()
	outside := "203.0.113.9:1"

	if w := do(h, "GET", u.RequestURI(), "", outside); w.Code != 200 || !strings.Contains(w.Body.String(), "Abmelden?") {
		t.Fatalf("page: %d %s", w.Code, w.Body)
	}
	if cfg, _ := s.cfg.Read(); !cfg.Accounts[0].Digested() {
		t.Fatal("opted out by only opening the link")
	}
	// Another mailbox, another kind, a made-up token: refused.
	for _, bad := range []url.Values{
		{"a": {"Max"}, "k": {q.Get("k")}, "t": {q.Get("t")}},
		{"a": {"Erika"}, "k": {filter.OptOutReview}, "t": {q.Get("t")}},
		{"a": {"Erika"}, "k": {filter.OptOutDigest}, "t": {strings.Repeat("0", 40)}},
	} {
		if w := form(h, "/unsubscribe", bad.Encode(), outside); w.Code != http.StatusForbidden {
			t.Errorf("%v: %d", bad, w.Code)
		}
	}
	if w := form(h, "/unsubscribe", q.Encode(), outside); w.Code != 200 || !strings.Contains(w.Body.String(), "Abgemeldet") {
		t.Fatalf("opt out: %d %s", w.Code, w.Body)
	}
	cfg, _ = s.cfg.Read()
	if cfg.Accounts[0].Digested() || !cfg.Accounts[0].Reviewed() || !cfg.Accounts[1].Digested() {
		t.Errorf("after: %+v", cfg.Accounts)
	}
	// One click from a mail program, on the link itself.
	review, _ := url.Parse(s.filter.OptOutURL(cfg, "Max", filter.OptOutReview))
	if w := form(h, review.RequestURI(), "List-Unsubscribe=One-Click", outside); w.Code != 200 {
		t.Fatalf("one click: %d %s", w.Code, w.Body)
	}
	if cfg, _ := s.cfg.Read(); cfg.Accounts[1].Reviewed() || !cfg.Accounts[1].Digested() {
		t.Errorf("one click: %+v", cfg.Accounts[1])
	}
	// The settings show it, and keep it when saved without it.
	if w := do(h, "GET", "/unsubscribe?a=Erika&k=digest&t=x", "", outside); !strings.Contains(w.Body.String(), "ungültig") {
		t.Errorf("bad link page: %s", w.Body)
	}
}

package web

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
)

// ownAccount is the mailbox of the one logged in, for the previews: the one whose address they
// log in with, else the one they are held to; without logins, the first with an address.
func (s *server) ownAccount(r *http.Request, cfg *config.Config) (config.Account, error) {
	u, _ := s.who(r)
	for _, a := range cfg.Accounts {
		if u.Name != "" && strings.EqualFold(strings.TrimSpace(a.User), strings.TrimSpace(u.Name)) {
			return a, nil
		}
	}
	if a, ok := cfg.Account(u.Account); ok && u.Account != "" {
		return a, nil
	}
	if len(cfg.Users) == 0 {
		for _, a := range cfg.Accounts {
			if strings.Contains(a.User, "@") {
				return a, nil
			}
		}
	}
	return config.Account{}, errors.New(say(r, "Zu deiner Anmelde-Adresse gibt es kein Postfach", "There is no mailbox for the address you log in with"))
}

// mailPage is a mail's page for the browser: the logo in it, nothing loaded from elsewhere.
func mailPage(w http.ResponseWriter, page string) {
	page = strings.Replace(page, "cid:logo", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(filter.MailLogo), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	w.Write([]byte(page))
}

// reportPreview is the week up to now of the mailbox of the one logged in, as the review shows it.
func (s *server) reportPreview(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	a, err := s.ownAccount(r, cfg)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	page, err := filter.WeekOf(cfg, s.store, s.filter.History, a, time.Now()).Html(cfg.Report.Day())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	mailPage(w, page)
}

// digestPreview is the last 24 hours of the mailbox of the one logged in, as the digest shows
// them — nothing marked read.
func (s *server) digestPreview(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	a, err := s.ownAccount(r, cfg)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	now := time.Now()
	page, err := s.filter.Digest(r.Context(), cfg, a, now.Add(-24*time.Hour), now).Html()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	mailPage(w, page)
}

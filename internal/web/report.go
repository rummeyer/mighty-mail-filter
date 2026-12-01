package web

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
)

// reportPreview is a mailbox's review of the week up to now as a page — the logo in it — to look
// at before it is sent.
func (s *server) reportPreview(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	accounts := filter.Reviewable(cfg)
	if name := r.URL.Query().Get("account"); name != "" {
		accounts = slices.DeleteFunc(accounts, func(a config.Account) bool { return a.Name != name })
	}
	if len(accounts) == 0 {
		fail(w, http.StatusNotFound, errors.New(say(r, "Kein Postfach mit einer Mail-Adresse", "No mailbox with a mail address")))
		return
	}
	page, err := filter.WeekOf(cfg, s.store, s.filter.History, accounts[0], time.Now()).Html(cfg.Report.Day())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	page = strings.Replace(page, "cid:logo", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(filter.MailLogo), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	w.Write([]byte(page))
}

// reportTest sends each mailbox its review of the week up to now, at once.
func (s *server) reportTest(w http.ResponseWriter, r *http.Request) {
	n, err := s.filter.SendReviews(time.Now())
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]int{"sent": n})
}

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
	name := r.URL.Query().Get("account")
	if name != "" {
		accounts = slices.DeleteFunc(accounts, func(a config.Account) bool { return a.Name != name })
	}
	if len(accounts) == 0 {
		msg := errors.New(say(r, "Kein Postfach bekommt einen Wochenrückblick", "No mailbox gets the weekly review"))
		if name != "" {
			msg = errors.New(say(r, "„"+name+"“ bekommt keinen Wochenrückblick — Haken und Mail-Adresse prüfen, dann speichern", "“"+name+"” gets no weekly review — check its tick and address, then save"))
		}
		fail(w, http.StatusNotFound, msg)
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
	var in struct {
		Account string `json:"account"`
	}
	if !read(w, r, &in) {
		return
	}
	n, err := s.filter.SendReviewsTo(time.Now(), in.Account)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]int{"sent": n})
}

// digestPreview is a mailbox's digest of the last 24 hours as a page, the logo in it.
func (s *server) digestPreview(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	accounts := filter.Reviewable(cfg)
	if name := r.URL.Query().Get("account"); name != "" {
		accounts = slices.DeleteFunc(accounts, func(a config.Account) bool { return a.Name != name })
	}
	if len(accounts) == 0 {
		fail(w, http.StatusNotFound, errors.New(say(r, "Kein Postfach bekommt Wochenrückblick und Überblick", "No mailbox gets the review and the digest")))
		return
	}
	now := time.Now()
	page, err := filter.DigestOf(cfg, s.store, accounts[0], now.Add(-24*time.Hour), now).Html()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	page = strings.Replace(page, "cid:logo", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(filter.MailLogo), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	w.Write([]byte(page))
}

// digestTest sends a mailbox its digest of the last 24 hours at once — nothing marked read.
func (s *server) digestTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Account string `json:"account"`
	}
	if !read(w, r, &in) {
		return
	}
	now := time.Now()
	n, err := s.filter.SendDigests(now.Add(-24*time.Hour), now, in.Account, false)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]int{"sent": n})
}

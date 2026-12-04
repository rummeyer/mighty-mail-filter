package web

import (
	"html/template"
	"net/http"
	"strings"

	"mighty-mail-filter/internal/filter"
)

// Opting out of the weekly review or the daily digest from the mail: no login — the link's token
// is for that mailbox and that mail only. The link shows a page asking first, as a mail program
// or a virus scanner opening links ahead would otherwise opt out unasked; a mail program's own
// button posts in one click (RFC 8058), and that opts out at once.

var optOutHTML = template.Must(template.New("optout").Parse(`<!doctype html>
<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Abmelden · mighty-mail-filter</title><link rel="stylesheet" href="/style.css"></head>
<body><main class="login-page"><div class="login-form">
<h1><img class="logo" src="/logo.webp" width="290" alt="mighty-mail-filter"></h1>
{{if .Done}}<h2>Abgemeldet</h2>
<p>Das Postfach <b>{{.Account}}</b> bekommt den {{.What}} nicht mehr. Wieder einschalten: auf der Seite unter Einstellungen › Postfächer.</p>
{{else if .Bad}}<h2>Link ungültig</h2>
<p>Dieser Abmelde-Link stimmt nicht – vielleicht unvollständig kopiert.</p>
{{else}}<h2>Abmelden?</h2>
<p>Den {{.What}} für das Postfach <b>{{.Account}}</b> nicht mehr schicken?</p>
<form method="post"><input type="hidden" name="a" value="{{.Account}}"><input type="hidden" name="k" value="{{.Kind}}"><input type="hidden" name="t" value="{{.Token}}">
<div class="actions"><button type="submit" class="strong">Abmelden</button></div></form>{{end}}
</div></main></body></html>`))

// optOutWhat is the kind of mail in words.
func optOutWhat(kind string) string {
	if kind == filter.OptOutDigest {
		return "täglichen Überblick"
	}
	return "Wochenrückblick"
}

// optOutPage asks before opting out.
func (s *server) optOutPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a, k, t := q.Get("a"), q.Get("k"), q.Get("t")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	optOutHTML.Execute(w, map[string]any{"Account": a, "Kind": k, "Token": t, "What": optOutWhat(k), "Bad": !s.filter.ValidOptOut(a, k, t)})
}

// optOut opts out: from the page's button, or a mail program's in one click.
func (s *server) optOut(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// The link's own query, as a mail program posts to it; else the page's form.
	get := func(k string) string {
		if v := r.URL.Query().Get(k); v != "" {
			return v
		}
		return r.PostForm.Get(k)
	}
	a, k, t := get("a"), get("k"), get("t")
	oneClick := strings.Contains(r.PostForm.Get("List-Unsubscribe"), "One-Click")
	if !s.filter.ValidOptOut(a, k, t) {
		if oneClick {
			http.Error(w, "invalid link", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		optOutHTML.Execute(w, map[string]any{"Bad": true})
		return
	}
	if err := s.filter.OptOut(a, k); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if oneClick {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	optOutHTML.Execute(w, map[string]any{"Done": true, "Account": a, "What": optOutWhat(k)})
}

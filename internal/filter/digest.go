package filter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

// The daily digest: each morning one mail per mailbox getting the weekly review, with the
// automails come since the one before — newsletters, notifications, order steps, parcels (the
// newest of each), coupons, and the coupons about to run out — and, unless the settings say to
// keep them unread, those mails marked read, so that they do not interrupt one by one. Sent once
// a day, by the review's sender; nothing sent when nothing came.

// DigestItem is a mail in the digest: who, what, and a note — a parcel's state, a coupon's date.
type DigestItem struct {
	From    string
	Subject string
	Note    string
}

// DigestGroup is a kind of mail in the digest, its mails the newest first.
type DigestGroup struct {
	Title string
	Items []DigestItem
}

// Digest is one mailbox's digest.
type Digest struct {
	Account  string
	To       string
	Since    time.Time
	Until    time.Time
	Groups   []DigestGroup
	Count    int
	Expiring []DigestItem // coupons running out within expiringDays, whenever they came
	MarkRead bool
	Link     string
	Home     string
	OptOut   string // the link to stop the digest for this mailbox

	mails []store.Mail // those listed, to be marked read
}

// expiringDays is how near its end a coupon is named in the digest, whenever it came.
const expiringDays = 3

// digestKinds are the groups of automails by the AI's kind, in their order.
var digestKinds = []struct{ kind, title string }{
	{"newsletter", "Newsletter"},
	{"shopping", "Werbung & Angebote"},
	{"order", "Bestellungen"},
	{"notification", "Benachrichtigungen"},
	{"social", "Soziale Netzwerke"},
}

// parcelWords are a parcel's states as the digest says them.
var parcelWords = map[string]string{
	"receipt": "Beleg", "announced": "angekündigt", "transit": "unterwegs",
	"out_for_delivery": "in Zustellung", "delivered": "zugestellt", "problem": "Problem",
}

// DigestOf is a mailbox's digest of the automails come from since until until.
func DigestOf(cfg *config.Config, st *store.Store, a config.Account, since, until time.Time) Digest {
	d := Digest{Account: a.Name, To: a.User, Since: since, Until: until, MarkRead: !cfg.Digest.KeepUnread, Link: cfg.Report.Link, Home: home(cfg)}
	mine := st.All(func(m *store.Mail) bool {
		return m.Account == a.Name && !m.IsSpam() && !config.InJunk(cfg, m) && m.Folder != a.Trash
	})
	var parcels, coupons []store.Mail
	kinds := map[string][]store.Mail{}
	today := time.Date(until.Year(), until.Month(), until.Day(), 0, 0, 0, 0, until.Location())
	for _, m := range mine {
		// Coupons running out soon, whenever they came.
		if m.Coupon && m.CouponExpires != "" {
			if end, err := time.ParseInLocation("2006-01-02", m.CouponExpires, until.Location()); err == nil && !end.Before(today) && end.Sub(today) <= expiringDays*24*time.Hour {
				d.Expiring = append(d.Expiring, DigestItem{From: m.From, Subject: m.Subject, Note: "bis " + end.Format("02.01.")})
			}
		}
		if !m.Date.After(since) || m.Date.After(until) {
			continue
		}
		switch {
		case m.Shipment != "":
			parcels = append(parcels, m)
		case m.Coupon:
			coupons = append(coupons, m)
		case cfg.IsBulk(&m):
			kind := m.Category
			if !isDigestKind(kind) {
				kind = "newsletter" // by a mailing list, without a kind of the AI's: a newsletter
			}
			kinds[kind] = append(kinds[kind], m)
		}
	}
	newestFirst := func(ms []store.Mail) {
		sort.Slice(ms, func(i, j int) bool { return ms[i].Date.After(ms[j].Date) })
	}
	add := func(title string, ms []store.Mail, note func(store.Mail) string) {
		if len(ms) == 0 {
			return
		}
		newestFirst(ms)
		g := DigestGroup{Title: title}
		for _, m := range ms {
			g.Items = append(g.Items, DigestItem{From: m.From, Subject: m.Subject, Note: note(m)})
			d.mails = append(d.mails, m)
		}
		d.Count += len(ms)
		d.Groups = append(d.Groups, g)
	}
	// A parcel by its newest mail: how far it got.
	newestFirst(parcels)
	seen := map[string]bool{}
	var latest []store.Mail
	for _, m := range parcels {
		ref := strings.ToLower(strings.TrimSpace(m.ShipmentRef))
		if ref != "" && seen[ref] {
			d.mails = append(d.mails, m) // read too: the newer one tells it
			continue
		}
		seen[ref] = true
		latest = append(latest, m)
	}
	add("Sendungen", latest, func(m store.Mail) string {
		note := parcelWords[m.Shipment]
		if m.ShipmentWhat != "" {
			note = strings.TrimSpace(m.ShipmentWhat + " · " + note)
		}
		return note
	})
	add("Gutscheine", coupons, func(m store.Mail) string {
		if m.CouponExpires == "" {
			return m.CouponWhat
		}
		if end, err := time.Parse("2006-01-02", m.CouponExpires); err == nil {
			return strings.TrimSpace(m.CouponWhat + " · bis " + end.Format("02.01.2006"))
		}
		return m.CouponWhat
	})
	for _, k := range digestKinds {
		add(k.title, kinds[k.kind], func(store.Mail) string { return "" })
	}
	return d
}

// isDigestKind says whether kind is one of the digest's kinds.
func isDigestKind(kind string) bool {
	for _, k := range digestKinds {
		if k.kind == kind {
			return true
		}
	}
	return false
}

// Empty says there is nothing to tell.
func (d Digest) Empty() bool { return d.Count == 0 && len(d.Expiring) == 0 }

// subject is the digest mail's subject.
func (d Digest) subject() string {
	return fmt.Sprintf("Dein Überblick: %d Automails · %s", d.Count, d.Account)
}

// digestPage is the digest's HTML, in the review's look.
var digestPage = template.Must(template.New("digest").Funcs(template.FuncMap{
	"num": func(n int) string { return thousands(n) },
	"day": func(t time.Time) string { return t.Local().Format("02.01.2006, 15:04") },
}).Parse(`<!doctype html>
<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light"><title>Dein Überblick</title></head>
<body style="margin:0;padding:0;background:#ececeb;">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="background:#ececeb;"><tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="640" cellspacing="0" cellpadding="0" style="max-width:640px;width:100%;background:#fbfbfa;border:1px solid #dedddb;font-family:ui-monospace,'SF Mono',Menlo,Consolas,'DejaVu Sans Mono',monospace;color:#2e2e2e;font-size:13px;line-height:1.55;">
<tr><td align="center" style="padding:26px 28px 6px;text-align:center;"><img src="cid:logo" width="290" align="center" alt="mighty-mail-filter" style="display:inline-block;margin:0 auto;width:290px;max-width:100%;height:auto;border:0;"></td></tr>
<tr><td style="padding:4px 28px 0;text-align:center;color:#6e6e6e;font-size:11px;letter-spacing:2px;text-transform:uppercase;">Dein Überblick · {{.Account}}</td></tr>
<tr><td style="padding:2px 28px 14px;text-align:center;color:#6e6e6e;">{{num .Count}} Automails seit {{day .Since}}{{if .MarkRead}} — als gelesen markiert{{end}}</td></tr>
{{if .Expiring}}<tr><td style="padding:10px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#b8984f;border-bottom:1px dotted #c2c2c2;padding-bottom:4px;margin-bottom:6px;">Gutscheine, die bald ablaufen</div>
{{range .Expiring}}<div style="padding:5px 0;border-bottom:1px dotted #c2c2c2;"><b>{{.From}}</b> · {{.Subject}} <span style="color:#b8984f;">{{.Note}}</span></div>{{end}}
</td></tr>{{end}}
{{range .Groups}}<tr><td style="padding:16px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#6e6e6e;border-bottom:1px dotted #c2c2c2;padding-bottom:4px;margin-bottom:6px;">{{.Title}} · {{len .Items}}</div>
{{range .Items}}<div style="padding:5px 0;border-bottom:1px dotted #c2c2c2;"><b>{{.From}}</b> · {{.Subject}}{{if .Note}}<br><span style="color:#6e6e6e;font-size:12px;">{{.Note}}</span>{{end}}</div>{{end}}
</td></tr>{{end}}
{{if .Link}}<tr><td style="padding:18px 28px 0;" align="center"><a href="{{.Link}}" style="display:inline-block;padding:8px 18px;border:1px solid #2e2e2e;color:#1a1a1a;text-decoration:none;letter-spacing:1px;">Zur Seite</a></td></tr>{{end}}
<tr><td style="padding:22px 28px 24px;color:#a0a0a0;font-size:11px;text-align:center;">{{if .Home}}<a href="{{.Home}}" style="color:#a0a0a0;">mighty-mail-filter</a>{{else}}mighty-mail-filter{{end}} · jeden Morgen für das Postfach {{.To}}{{if .OptOut}}<br><a href="{{.OptOut}}" style="color:#a0a0a0;">Überblick abbestellen</a>{{end}}</td></tr>
</table>
</td></tr></table>
</body></html>`))

// Html is the digest as a page.
func (d Digest) Html() (string, error) {
	var b bytes.Buffer
	err := digestPage.Execute(&b, d)
	return b.String(), err
}

// text is the digest as plain text.
func (d Digest) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Dein Überblick · %s\n%d Automails seit %s\n", d.Account, d.Count, d.Since.Local().Format("02.01.2006, 15:04"))
	if len(d.Expiring) > 0 {
		b.WriteString("\nGutscheine, die bald ablaufen\n")
		for _, it := range d.Expiring {
			fmt.Fprintf(&b, "- %s · %s %s\n", it.From, it.Subject, it.Note)
		}
	}
	for _, g := range d.Groups {
		fmt.Fprintf(&b, "\n%s · %d\n", g.Title, len(g.Items))
		for _, it := range g.Items {
			fmt.Fprintf(&b, "- %s · %s", it.From, it.Subject)
			if it.Note != "" {
				fmt.Fprintf(&b, " (%s)", it.Note)
			}
			b.WriteString("\n")
		}
	}
	if d.Link != "" {
		fmt.Fprintf(&b, "\nZur Seite: %s\n", d.Link)
	}
	if d.OptOut != "" {
		fmt.Fprintf(&b, "\nÜberblick abbestellen: %s\n", d.OptOut)
	}
	return b.String()
}

// markRead marks the mails listed read, folder by folder, as the store too.
func (f *Filter) markRead(cfg *config.Config, d Digest) {
	type place struct {
		folder   string
		validity uint32
	}
	byPlace := map[place][]uint32{}
	var ids []string
	for _, m := range d.mails {
		if m.Seen {
			continue
		}
		p := place{m.Folder, m.UIDValidity}
		byPlace[p] = append(byPlace[p], m.UID)
		ids = append(ids, m.ID)
	}
	a, ok := cfg.Account(d.Account)
	if !ok || len(ids) == 0 {
		return
	}
	for p, uids := range byPlace {
		if err := mailbox.MarkSeen(a, p.folder, p.validity, uids); err != nil {
			f.Log.Printf("%s: digest: marking read in %s: %v", a.Name, p.folder, err)
		}
	}
	for _, id := range ids {
		f.Store.Update(id, func(m *store.Mail) { m.Seen = true })
	}
}

// SendDigests sends each mailbox getting the review its digest of what came since since — the
// one of that name only, if given; mark, the mails listed marked read as set. How many were sent.
func (f *Filter) SendDigests(since, until time.Time, only string, mark bool) (int, error) {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, a := range Reviewable(cfg) {
		if (only != "" && a.Name != only) || (only == "" && !a.Digested()) {
			continue
		}
		d := DigestOf(cfg, f.Store, a, since, until)
		d.OptOut = f.OptOutURL(cfg, a.Name, OptOutDigest)
		if !mark {
			d.MarkRead = false
		}
		if d.Empty() {
			continue
		}
		page, err := d.Html()
		if err == nil {
			err = sendMail(cfg.Report, a.User, pageMail(cfg.Report.From, a.User, d.subject(), page, d.text(), "digest", d.OptOut, time.Now()))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
			continue
		}
		sent++
		f.Log.Printf("%s: digest sent, %d automail(s)", a.Name, d.Count)
		if d.MarkRead {
			f.markRead(cfg, d)
		}
	}
	return sent, errors.Join(errs...)
}

// digestState is when the digest was last sent, beside the index.
type digestState struct {
	Sent time.Time `json:"sent"`
}

// DigestLoop sends the digest once a day once due, looking every quarter of an hour, until ctx
// ends. Switched on, the first at the next time due, with what came since then.
func (f *Filter) DigestLoop(ctx context.Context) {
	path := filepath.Join(f.Cfg.Dir(), "mighty-mail-filter-digest.json")
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		if cfg, err := f.Cfg.Read(); err == nil && cfg.Digest.On {
			var st digestState
			store.ReadJSON(path, &st)
			now := time.Now()
			if due := cfg.Digest.Due(now); st.Sent.Before(due) {
				if st.Sent.IsZero() {
					st.Sent = now
				} else {
					// Tried once a day, sent or not: a password refused is not tried again and again.
					if _, err := f.SendDigests(st.Sent, now, "", true); err != nil {
						f.Log.Printf("digest: %v", err)
					}
					st.Sent = now
				}
				store.WriteJSON(path, st)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

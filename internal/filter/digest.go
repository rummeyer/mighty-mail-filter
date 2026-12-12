package filter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"mighty-mail-filter/internal/ai"
	"net/mail"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

// The daily digest: each morning one mail per mailbox, of what came since the one before — first
// the mails someone wrote, each summed up by the AI with what the writer wants; then the other
// mails that are no automail (invoices, bookings); then the automails — newsletters,
// notifications, order steps, parcels (the newest of each), coupons, and the coupons about to run
// out — and, unless the settings say to keep them unread, those automails marked read, so that
// they do not interrupt one by one. Sent once a day, by the review's sender; nothing sent when
// nothing came.

// DigestItem is a mail in the digest: who, what, and a note — a parcel's state, a coupon's date.
type DigestItem struct {
	From    string
	Subject string
	Note    string
}

// PersonMail is a mail someone wrote: who, when, what about — and its gist and what is asked, by
// the AI, when it could be asked.
type PersonMail struct {
	From    string
	Addr    string
	Subject string
	Date    time.Time
	Gist    string
	Action  string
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
	People   []PersonMail  // mails someone wrote, the newest first: never marked read
	Others   []DigestItem  // the rest not automail — invoices, bookings and the like: never marked read
	NoGist   string        // why there are no summaries, when the AI could not be asked
	Groups   []DigestGroup // the automails by kind
	Count    int           // automails
	Expiring []DigestItem  // coupons running out within expiringDays, whenever they came
	MarkRead bool
	Link     string
	Home     string
	OptOut   string // the link to stop the digest for this mailbox

	mails  []store.Mail // those listed, to be marked read
	people []store.Mail // the People's mails, in their order
}

// wroteBy says whether a mail is one someone wrote — personal or work, or of no kind and by no
// mailing list — not a machine's.
func wroteBy(m store.Mail) bool {
	switch m.Category {
	case "personal", "work":
		return true
	case "", "other":
		return !m.Listed
	}
	return false
}

// otherWords are the kinds of the other mails as the digest says them.
var otherWords = map[string]string{
	"finance": "Finanzen", "travel": "Reise", "order": "Bestellung", "notification": "Benachrichtigung",
	"shopping": "Einkauf", "newsletter": "Newsletter", "social": "Soziale Netzwerke", "other": "",
}

// maxGists is how many mails' summaries the AI is asked for at once.
const maxGists = 20

// summarize has the AI sum up the mails someone wrote; without it — no key, the budget spent —
// each keeps the beginning of its text, and the digest says why.
func (f *Filter) summarize(ctx context.Context, cfg *config.Config, d *Digest) {
	if len(d.people) == 0 {
		return
	}
	bot, err := ai.NewAI(cfg)
	for start := 0; err == nil && start < len(d.people); start += maxGists {
		end := min(start+maxGists, len(d.people))
		var got map[int]ai.Summary
		got, err = bot.Summaries(ctx, d.people[start:end])
		for i, s := range got {
			if s.Gist != "" {
				d.People[start+i].Gist = s.Gist
			}
			d.People[start+i].Action = s.Action
		}
	}
	if err != nil {
		d.NoGist = "Ohne Zusammenfassung: " + err.Error()
		f.Log.Printf("%s: digest without summaries: %v", d.Account, err)
	}
}

// Digest is a mailbox's digest with the mails someone wrote summed up.
func (f *Filter) Digest(ctx context.Context, cfg *config.Config, a config.Account, since, until time.Time) Digest {
	d := DigestOf(cfg, f.Store, a, since, until)
	f.summarize(ctx, cfg, &d)
	return d
}

// Digested are the mailboxes getting the daily digest: with an address to send to, not opted out.
func Digested(cfg *config.Config) []config.Account {
	var out []config.Account
	for _, a := range cfg.Accounts {
		if _, err := mail.ParseAddress(a.User); err == nil && a.Digested() {
			out = append(out, a)
		}
	}
	return out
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
		case strings.EqualFold(m.FromAddr, a.User):
			// one's own, sent to oneself: nothing to tell
		case wroteBy(m):
			d.People = append(d.People, PersonMail{From: m.From, Addr: m.FromAddr, Subject: m.Subject, Date: m.Date, Gist: store.Cut(m.Snippet, 200)})
			d.people = append(d.people, m)
		default:
			d.Others = append(d.Others, DigestItem{From: m.From, Subject: m.Subject, Note: otherWords[m.Category]})
		}
	}
	sort.SliceStable(d.People, func(i, j int) bool { return d.People[i].Date.After(d.People[j].Date) })
	sort.SliceStable(d.people, func(i, j int) bool { return d.people[i].Date.After(d.people[j].Date) })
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
func (d Digest) Empty() bool {
	return d.Count == 0 && len(d.Expiring) == 0 && len(d.People) == 0 && len(d.Others) == 0
}

// subject is the digest mail's subject.
func (d Digest) subject() string {
	var parts []string
	switch len(d.People) {
	case 0:
		parts = append(parts, "keine persönlichen Mails")
	case 1:
		parts = append(parts, "1 persönliche Mail")
	default:
		parts = append(parts, fmt.Sprintf("%d persönliche Mails", len(d.People)))
	}
	if d.Count > 0 {
		parts = append(parts, fmt.Sprintf("%d Automails", d.Count))
	}
	return fmt.Sprintf("Dein Überblick: %s · %s", strings.Join(parts, ", "), d.Account)
}

// digestPage is the digest's HTML, in the review's look.
var digestPage = template.Must(template.New("digest").Funcs(template.FuncMap{
	"num":  func(n int) string { return thousands(n) },
	"day":  func(t time.Time) string { return t.Local().Format("02.01.2006, 15:04") },
	"time": func(t time.Time) string { return t.Local().Format("02.01., 15:04") },
}).Parse(`<!doctype html>
<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light"><title>Dein Überblick</title></head>
<body style="margin:0;padding:0;background:#ececeb;">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="background:#ececeb;"><tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="640" cellspacing="0" cellpadding="0" style="max-width:640px;width:100%;background:#fbfbfa;border:1px solid #dedddb;font-family:ui-monospace,'SF Mono',Menlo,Consolas,'DejaVu Sans Mono',monospace;color:#2e2e2e;font-size:13px;line-height:1.55;">
<tr><td align="center" style="padding:24px 28px 8px;"><table role="presentation" align="center" cellspacing="0" cellpadding="0"><tr><td style="vertical-align:middle;"><img src="cid:logo" width="26" height="26" alt="" style="display:block;width:26px;height:26px;border:0;border-radius:5px;image-rendering:pixelated;"></td><td style="padding-left:10px;vertical-align:middle;font-weight:600;font-size:14px;letter-spacing:2px;text-transform:uppercase;color:#1b1b1b;white-space:nowrap;">mighty-mail-filter</td></tr></table></td></tr>
<tr><td style="padding:4px 28px 0;text-align:center;color:#6e6e6e;font-size:11px;letter-spacing:2px;text-transform:uppercase;">Dein Überblick · {{.Account}}</td></tr>
<tr><td style="padding:2px 28px 14px;text-align:center;color:#6e6e6e;">seit {{day .Since}}: {{len .People}} persönliche, {{num .Count}} Automails{{if and .MarkRead .Count}} — die Automails als gelesen markiert{{end}}</td></tr>
{{if .People}}<tr><td style="padding:10px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#2e2e2e;border-bottom:1px solid #2e2e2e;padding-bottom:4px;margin-bottom:6px;">Wer dir geschrieben hat · {{len .People}}</div>
{{range .People}}<div style="padding:8px 0;border-bottom:1px dotted #c2c2c2;"><b>{{.From}}</b> <span style="color:#6e6e6e;font-size:12px;">{{time .Date}}</span><br><span style="color:#6e6e6e;">{{.Subject}}</span>{{if .Gist}}<br>{{.Gist}}{{end}}{{if .Action}}<br><span style="color:#b8984f;">→ {{.Action}}</span>{{end}}</div>{{end}}
{{if .NoGist}}<div style="padding:6px 0;color:#a0a0a0;font-size:11px;">{{.NoGist}}</div>{{end}}
</td></tr>{{end}}
{{if .Others}}<tr><td style="padding:16px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#6e6e6e;border-bottom:1px dotted #c2c2c2;padding-bottom:4px;margin-bottom:6px;">Weitere Mails · {{len .Others}}</div>
{{range .Others}}<div style="padding:5px 0;border-bottom:1px dotted #c2c2c2;"><b>{{.From}}</b> · {{.Subject}}{{if .Note}} <span style="color:#6e6e6e;font-size:12px;">{{.Note}}</span>{{end}}</div>{{end}}
</td></tr>{{end}}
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
	fmt.Fprintf(&b, "Dein Überblick · %s\nseit %s: %d persönliche, %d Automails\n", d.Account, d.Since.Local().Format("02.01.2006, 15:04"), len(d.People), d.Count)
	if len(d.People) > 0 {
		b.WriteString("\nWer dir geschrieben hat\n")
		for _, p := range d.People {
			fmt.Fprintf(&b, "- %s (%s): %s\n", p.From, p.Date.Local().Format("02.01., 15:04"), p.Subject)
			if p.Gist != "" {
				fmt.Fprintf(&b, "  %s\n", p.Gist)
			}
			if p.Action != "" {
				fmt.Fprintf(&b, "  → %s\n", p.Action)
			}
		}
		if d.NoGist != "" {
			fmt.Fprintf(&b, "  (%s)\n", d.NoGist)
		}
	}
	if len(d.Others) > 0 {
		b.WriteString("\nWeitere Mails\n")
		for _, it := range d.Others {
			fmt.Fprintf(&b, "- %s · %s\n", it.From, it.Subject)
		}
	}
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

// SendDigests sends each mailbox getting the digest what came since since — the one of that
// name only, if given. mark: whether the automails listed are marked read; nil, as the settings
// say. How many were sent.
func (f *Filter) SendDigests(since, until time.Time, only string, mark *bool) (int, error) {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, a := range Digested(cfg) {
		if only != "" && a.Name != only {
			continue
		}
		d := f.Digest(context.Background(), cfg, a, since, until)
		d.OptOut = f.OptOutURL(cfg, a.Name, OptOutDigest)
		if mark != nil {
			d.MarkRead = *mark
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
		f.Log.Printf("%s: digest sent, %d personal mail(s), %d automail(s)", a.Name, len(d.People), d.Count)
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
					if _, err := f.SendDigests(st.Sent, now, "", nil); err != nil {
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

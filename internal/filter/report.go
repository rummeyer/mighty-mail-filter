package filter

import (
	"bytes"
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"mighty-mail-filter/internal/ai"
	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

// home is the page's address as the home network reaches it: the one set for the review, else
// this machine's name in .local and the port it listens on — http://raspberrypi.local:8596.
func home(cfg *config.Config) string {
	if cfg.Report.Link != "" {
		return cfg.Report.Link
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		return ""
	}
	host = strings.Split(host, ".")[0]
	port := "8596"
	if _, p, err := net.SplitHostPort(cfg.Web.Listen); err == nil && p != "" {
		port = p
	}
	return "http://" + host + ".local:" + port
}

// Week is one mailbox's week, as the review tells it.
type Week struct {
	Account   string
	To        string
	From      time.Time
	Until     time.Time
	Arrived   int
	ToJunk    int
	ToJunkBy  int // of those, by the filter itself
	ToTrash   int
	ToTrashBy int
	ToInbox   int
	Phish     []store.Mail
	Waiting   int // spam where it arrived, to be looked at
	Senders   []Sender
	Big       []store.Mail
	Spent     float64
	Budget    float64
	Link      string
	Home      string // the page's address for the footer: Link, else this machine's on the home network
	OptOut    string // the link to stop the review for this mailbox; "" without a page to link to
}

// week gathers a mailbox's week up to until: from the mail known and the history of moves.
func WeekOf(cfg *config.Config, st *store.Store, h *store.History, acc config.Account, until time.Time) Week {
	from := until.AddDate(0, 0, -7)
	w := Week{Account: acc.Name, To: acc.User, From: from, Until: until, Budget: cfg.Budget(), Link: cfg.Report.Link, Home: home(cfg)}
	w.Spent, _ = ai.Spending.Spent()
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(until) }
	mine := st.All(func(m *store.Mail) bool { return m.Account == acc.Name })
	var arrived []store.Mail
	for _, m := range mine {
		if in(m.Date) {
			arrived = append(arrived, m)
			if m.Phish != "" && m.IsSpam() {
				w.Phish = append(w.Phish, m)
			}
		}
		if m.IsSpam() && !config.InJunk(cfg, &m) {
			w.Waiting++
		}
	}
	w.Arrived = len(arrived)
	for _, mv := range h.Since(from) {
		if mv.Account != acc.Name || !in(mv.At) {
			continue
		}
		n := len(mv.Mails) - mv.Back
		switch mv.Kind {
		case "junk":
			w.ToJunk += n
			if mv.Auto {
				w.ToJunkBy += n
			}
		case "trash":
			w.ToTrash += n
			if mv.Auto {
				w.ToTrashBy += n
			}
			// Gone to the trash, which is not read: counted as come all the same.
			for _, m := range mv.Mails {
				if in(m.Date) {
					w.Arrived++
				}
			}
		case "inbox":
			w.ToInbox += n
		}
	}
	w.Senders = Loudest(cfg, arrived, st.Learned().Senders, 5)
	w.Big = Biggest(cfg, arrived, 3)
	if len(w.Phish) > 5 {
		w.Phish = w.Phish[:5]
	}
	return w
}

//go:embed mail-icon.png
var MailLogo []byte

// reportPage is the review's HTML: the page's look — greys, one panel, dotted rules, one
// monospaced font — in tables and inline styles, as mail programs want them.
var reportPage = template.Must(template.New("report").Funcs(template.FuncMap{
	"day":  func(t time.Time) string { return t.Local().Format("02.01.2006") },
	"num":  func(n int) string { return thousands(n) },
	"size": func(n uint32) string { return mailbox.SizeText(int64(n)) },
	"bytes": func(n int64) string {
		return mailbox.SizeText(n)
	},
	"money": func(f float64) string { return strings.Replace(fmt.Sprintf("%.2f", f), ".", ",", 1) },
	"phish": phishWords,
	"tile": func(label string, n int, note, color string) tileOf {
		return tileOf{label, n, note, template.CSS(color)}
	},
}).Parse(`<!doctype html>
<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light"><title>Wochenrückblick</title></head>
<body style="margin:0;padding:0;background:#ececeb;">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="background:#ececeb;"><tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="640" cellspacing="0" cellpadding="0" style="max-width:640px;width:100%;background:#fbfbfa;border:1px solid #dedddb;font-family:ui-monospace,'SF Mono',Menlo,Consolas,'DejaVu Sans Mono',monospace;color:#2e2e2e;font-size:13px;line-height:1.55;">
<tr><td align="center" style="padding:24px 28px 8px;"><table role="presentation" align="center" cellspacing="0" cellpadding="0"><tr><td style="vertical-align:middle;"><img src="cid:logo" width="26" height="26" alt="" style="display:block;width:26px;height:26px;border:0;border-radius:5px;image-rendering:pixelated;"></td><td style="padding-left:10px;vertical-align:middle;font-weight:600;font-size:14px;letter-spacing:2px;text-transform:uppercase;color:#1b1b1b;white-space:nowrap;">mighty-mail-filter</td></tr></table></td></tr>
<tr><td style="padding:4px 28px 0;text-align:center;color:#6e6e6e;font-size:11px;letter-spacing:2px;text-transform:uppercase;">Wochenrückblick · {{.Account}}</td></tr>
<tr><td style="padding:2px 28px 18px;text-align:center;color:#6e6e6e;">{{.Span}}</td></tr>

<tr><td style="padding:0 20px;">
<table role="presentation" width="100%" cellspacing="8" cellpadding="0"><tr>
{{template "tile" (tile "Neu" .Arrived "angekommen" "#1a1a1a")}}
{{template "tile" (tile "Spam" .ToJunk (printf "%s davon von selbst" (num .ToJunkBy)) "#a3432f")}}
{{template "tile" (tile "Papierkorb" .ToTrash (printf "%s davon von selbst" (num .ToTrashBy)) "#6e6e6e")}}
</tr></table>
</td></tr>

{{if or .Waiting .ToInbox}}<tr><td style="padding:6px 28px 0;">
{{if .Waiting}}<p style="margin:0 0 6px;"><span style="color:#b8984f;">●</span> <b>{{num .Waiting}}</b> {{if eq .Waiting 1}}Mail wartet{{else}}Mails warten{{end}} als Spam erkannt im Posteingang auf deinen Blick.</p>{{end}}
{{if .ToInbox}}<p style="margin:0 0 6px;"><span style="color:#3f7d4e;">●</span> <b>{{num .ToInbox}}</b> {{if eq .ToInbox 1}}Mail{{else}}Mails{{end}} aus dem Spam-Ordner zurück in den Posteingang.</p>{{end}}
</td></tr>{{end}}

{{if .Phish}}<tr><td style="padding:18px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#a3432f;border-bottom:1px dotted #c2c2c2;padding-bottom:4px;margin-bottom:6px;">Gefälschte Absender</div>
{{range .Phish}}<div style="padding:5px 0;border-bottom:1px dotted #c2c2c2;"><b>{{.From}}</b> <span style="color:#6e6e6e;">&lt;{{.FromAddr}}&gt;</span><br>{{.Subject}}<br><span style="color:#a3432f;font-size:12px;">{{phish .Phish}}</span></div>{{end}}
</td></tr>{{end}}

{{if .Senders}}<tr><td style="padding:18px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#6e6e6e;border-bottom:1px dotted #c2c2c2;padding-bottom:4px;margin-bottom:6px;">Die lautesten Absender der Woche</div>
<table role="presentation" width="100%" cellspacing="0" cellpadding="0">
{{range .Senders}}<tr><td style="padding:4px 10px 4px 0;border-bottom:1px dotted #c2c2c2;text-align:right;width:3em;font-weight:bold;">{{num .Count}}</td><td style="padding:4px 0;border-bottom:1px dotted #c2c2c2;">{{.Name}} <span style="color:#6e6e6e;">{{.Key}}</span></td></tr>{{end}}
</table>
</td></tr>{{end}}

{{if .Big}}<tr><td style="padding:18px 28px 0;">
<div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#6e6e6e;border-bottom:1px dotted #c2c2c2;padding-bottom:4px;margin-bottom:6px;">Die größten neuen Mails</div>
<table role="presentation" width="100%" cellspacing="0" cellpadding="0">
{{range .Big}}<tr><td style="padding:4px 10px 4px 0;border-bottom:1px dotted #c2c2c2;text-align:right;white-space:nowrap;width:5em;">{{size .Size}}</td><td style="padding:4px 0;border-bottom:1px dotted #c2c2c2;">{{.From}} · {{.Subject}}</td></tr>{{end}}
</table>
</td></tr>{{end}}

<tr><td style="padding:18px 28px 0;color:#6e6e6e;font-size:12px;">KI diesen Monat: {{money .Spent}} $ von {{money .Budget}} $.</td></tr>
{{if .Link}}<tr><td style="padding:18px 28px 0;" align="center"><a href="{{.Link}}" style="display:inline-block;padding:8px 18px;border:1px solid #2e2e2e;color:#1a1a1a;text-decoration:none;letter-spacing:1px;">Zur Seite</a></td></tr>{{end}}
<tr><td style="padding:22px 28px 24px;color:#a0a0a0;font-size:11px;text-align:center;">{{if .Home}}<a href="{{.Home}}" style="color:#a0a0a0;">mighty-mail-filter</a>{{else}}mighty-mail-filter{{end}} · jeden {{.Weekday}} für das Postfach {{.To}}{{if .OptOut}}<br><a href="{{.OptOut}}" style="color:#a0a0a0;">Wochenrückblick abbestellen</a>{{end}}</td></tr>
</table>
</td></tr></table>
</body></html>
{{define "tile"}}<td width="33%" valign="top" style="background:#f1f1ef;border:1px solid #dedddb;padding:12px 10px;text-align:center;"><div style="font-size:11px;letter-spacing:2px;text-transform:uppercase;color:#6e6e6e;">{{.Label}}</div><div style="font-size:26px;font-weight:bold;color:{{.Color}};padding:4px 0;">{{num .N}}</div><div style="font-size:11px;color:#6e6e6e;">{{.Note}}</div></td>{{end}}`))

// tileOf is one number of the week in a tile.
type tileOf struct {
	Label string
	N     int
	Note  string
	Color template.CSS
}

// weekdayNames are the days in German, Sunday first.
var weekdayNames = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}

// html is the review as a page.
func (w Week) Html(day time.Weekday) (string, error) {
	var b bytes.Buffer
	err := reportPage.Execute(&b, struct {
		Week
		Weekday string
	}{w, weekdayNames[day]})
	return b.String(), err
}

// text is the review as plain text, for mail programs that show no HTML.
func (w Week) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Wochenrückblick %s, %s\n\n", w.Account, w.Span())
	fmt.Fprintf(&b, "Neu angekommen: %s\nIn den Spam-Ordner: %s (%s von selbst)\nIn den Papierkorb: %s (%s von selbst)\n", thousands(w.Arrived), thousands(w.ToJunk), thousands(w.ToJunkBy), thousands(w.ToTrash), thousands(w.ToTrashBy))
	if w.ToInbox > 0 {
		fmt.Fprintf(&b, "Zurück in den Posteingang: %s\n", thousands(w.ToInbox))
	}
	if w.Waiting > 0 {
		fmt.Fprintf(&b, "Als Spam erkannt, noch im Posteingang: %s\n", thousands(w.Waiting))
	}
	if len(w.Phish) > 0 {
		b.WriteString("\nGefälschte Absender:\n")
		for _, m := range w.Phish {
			fmt.Fprintf(&b, "- %s <%s>: %s (%s)\n", m.From, m.FromAddr, m.Subject, phishWords(m.Phish))
		}
	}
	if len(w.Senders) > 0 {
		b.WriteString("\nDie lautesten Absender der Woche:\n")
		for _, s := range w.Senders {
			fmt.Fprintf(&b, "%5s  %s %s\n", thousands(s.Count), s.Name, s.Key)
		}
	}
	fmt.Fprintf(&b, "\nKI diesen Monat: %.2f $ von %.2f $\n", w.Spent, w.Budget)
	if w.Link != "" {
		fmt.Fprintf(&b, "\n%s\n", w.Link)
	}
	if w.OptOut != "" {
		fmt.Fprintf(&b, "\nWochenrückblick abbestellen: %s\n", w.OptOut)
	}
	return b.String()
}

// phishWords is why a mail looks faked, in German, as the page says it.
func phishWords(phish string) string {
	p := strings.Split(phish, "|")
	switch {
	case p[0] == "dmarc" && len(p) > 1:
		return "Die DMARC-Prüfung schlug fehl: nicht von " + p[1] + "."
	case p[0] == "named" && len(p) > 2:
		return "Der Name nennt " + p[1] + ", die Adresse ist bei " + p[2] + "."
	case p[0] == "name" && len(p) > 2:
		return "Gibt sich als „" + p[1] + "“ aus, kommt aber unsigniert von " + p[2] + "."
	}
	return ""
}

// thousands is a count with German thousands dots: 12.345.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// subject is the review's subject line.
func (w Week) subject() string {
	return fmt.Sprintf("Wochenrückblick %s · %s", w.Span(), w.Account)
}

// Span is the week as said in the subject and the mail alike: from its first day to the day it
// ends — sent at eight on a Monday, it holds that Monday's early mail too.
func (w Week) Span() string {
	return w.From.Local().Format("02.01.2006") + " – " + w.Until.Local().Format("02.01.2006")
}

// message is the review as a mail: HTML with the logo in it, and plain text beside.
func (w Week) message(from string, day time.Weekday, now time.Time) ([]byte, error) {
	page, err := w.Html(day)
	if err != nil {
		return nil, err
	}
	return pageMail(from, w.To, w.subject(), page, w.text(), "review", w.OptOut, now), nil
}

// pageMail is a mail in the page's look: its HTML with the logo in it, and its text for mail
// programs that show no HTML — from the review's sender to one mailbox. With optOut, the
// List-Unsubscribe headers too: a mail program's own button stops it in one click (RFC 8058).
func pageMail(from, to, subject, page, text, kind, optOut string, now time.Time) []byte {
	var b bytes.Buffer
	outer, related := "mmf-alt-"+strconv.FormatInt(now.UnixNano(), 36), "mmf-rel-"+strconv.FormatInt(now.UnixNano()+1, 36)
	host := "mighty-mail-filter"
	if at := strings.LastIndex(from, "@"); at >= 0 {
		host = from[at+1:]
	}
	header := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	header("From", (&mail.Address{Name: "mighty-mail-filter", Address: from}).String())
	header("To", (&mail.Address{Address: to}).String())
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", fmt.Sprintf("<%s-%d@%s>", kind, now.UnixNano(), host))
	header("MIME-Version", "1.0")
	header("Auto-Submitted", "auto-generated")
	if optOut != "" {
		header("List-Unsubscribe", "<"+optOut+">")
		header("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}
	header("Content-Type", fmt.Sprintf(`multipart/alternative; boundary="%s"`, outer))
	b.WriteString("\r\n")
	part := func(boundary, contentType, encoding string, body []byte, extra ...string) {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s\r\nContent-Transfer-Encoding: %s\r\n", boundary, contentType, encoding)
		for _, e := range extra {
			b.WriteString(e + "\r\n")
		}
		b.WriteString("\r\n")
		b.Write(body)
		b.WriteString("\r\n")
	}
	qp := func(s string) []byte {
		var out bytes.Buffer
		wr := quotedprintable.NewWriter(&out)
		wr.Write([]byte(strings.ReplaceAll(s, "\n", "\r\n")))
		wr.Close()
		return out.Bytes()
	}
	part(outer, "text/plain; charset=utf-8", "quoted-printable", qp(text))
	fmt.Fprintf(&b, "--%s\r\nContent-Type: multipart/related; boundary=\"%s\"\r\n\r\n", outer, related)
	part(related, "text/html; charset=utf-8", "quoted-printable", qp(page))
	logo := base64.StdEncoding.EncodeToString(MailLogo)
	var lines strings.Builder
	for i := 0; i < len(logo); i += 76 {
		lines.WriteString(logo[i:min(i+76, len(logo))] + "\r\n")
	}
	part(related, "image/png", "base64", []byte(lines.String()), "Content-ID: <logo>", `Content-Disposition: inline; filename="logo.png"`)
	fmt.Fprintf(&b, "--%s--\r\n--%s--\r\n", related, outer)
	return b.Bytes()
}

// smtpTimeout is how long a server is given to answer.
const smtpTimeout = 30 * time.Second

// sendMail hands a mail to the review's SMTP server: by TLS on 465, else by STARTTLS.
func sendMail(r config.ReportConfig, to string, msg []byte) error {
	if r.Host == "" || r.From == "" || r.Password == "" {
		return errors.New("the review's sender is not set up: address, server and password")
	}
	addr := net.JoinHostPort(r.Host, strconv.Itoa(r.SMTPPort()))
	tlsCfg := &tls.Config{ServerName: r.Host}
	dialer := &net.Dialer{Timeout: smtpTimeout}
	var conn net.Conn
	var err error
	if r.SMTPPort() == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(2 * time.Minute))
	c, err := smtp.NewClient(conn, r.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if r.SMTPPort() != 465 {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the server offers no STARTTLS: the password would go unencrypted")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if err := c.Auth(smtp.PlainAuth("", r.SMTPUser(), r.Password, r.Host)); err != nil {
		return err
	}
	if err := c.Mail(r.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(msg); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// reviewable are the mailboxes a review goes to: those whose login is an address.
func Reviewable(cfg *config.Config) []config.Account {
	var out []config.Account
	for _, a := range cfg.Accounts {
		if _, err := mail.ParseAddress(a.User); err == nil && a.Reviewed() {
			out = append(out, a)
		}
	}
	return out
}

// SendReviews sends each mailbox its week up to until; it says to how many, and what failed.
func (f *Filter) SendReviews(until time.Time) (int, error) {
	return f.SendReviewsTo(until, "")
}

// SendReviewsTo sends the review as SendReviews does — to the mailbox of that name only, if one
// is given.
func (f *Filter) SendReviewsTo(until time.Time, only string) (int, error) {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	to := Reviewable(cfg)
	if only != "" {
		to = slices.DeleteFunc(to, func(a config.Account) bool { return a.Name != only })
		if len(to) == 0 {
			return 0, fmt.Errorf("%s gets no weekly review", only)
		}
	}
	for _, a := range to {
		w := WeekOf(cfg, f.Store, f.History, a, until)
		w.OptOut = f.OptOutURL(cfg, a.Name, OptOutReview)
		msg, err := w.message(cfg.Report.From, cfg.Report.Day(), time.Now())
		if err == nil {
			err = sendMail(cfg.Report, a.User, msg)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
			continue
		}
		sent++
		f.Log.Printf("%s: weekly review sent", a.Name)
	}
	if len(Reviewable(cfg)) == 0 {
		errs = append(errs, errors.New("no mailbox with an address to send to, and the review ticked"))
	}
	return sent, errors.Join(errs...)
}

// reportState is when the review was last sent, beside the index.
type reportState struct {
	Sent time.Time `json:"sent"`
}

// ReviewLoop sends the weekly review once it is due, looking every quarter of an hour, until ctx
// ends. A review missed — the machine off — is sent once it is back, not twice.
func (f *Filter) ReviewLoop(ctx context.Context) {
	path := filepath.Join(f.Cfg.Dir(), "mighty-mail-filter-report.json")
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		if cfg, err := f.Cfg.Read(); err == nil && cfg.Report.Enabled {
			var st reportState
			store.ReadJSON(path, &st)
			now := time.Now()
			due := cfg.Report.Due(now)
			if st.Sent.Before(due) {
				if st.Sent.IsZero() {
					// Switched on: the first at the next time due, not at once.
					st.Sent = now
					store.WriteJSON(path, st)
				} else {
					// Tried once a week only, sent or not: a password refused, tried every
					// quarter of an hour, would get the sender's account locked.
					if _, err := f.SendReviews(due); err != nil {
						f.Log.Printf("weekly review: %v", err)
					}
					store.WriteJSON(path, reportState{Sent: now})
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

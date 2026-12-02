package filter

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
)

// Exporting a mailbox: every mail of every folder — not the trash, not the junk folder — without
// its attachments, as .eml files in a ZIP, mailed to the mailbox's own address once done. It can
// take a while, so it runs on its own, its progress kept for the page. A ZIP bigger than
// ExportPartMax goes in parts, a mail each: mail servers take attachments of 20–25 MB at most.

// ExportPartMax is how big one part of the ZIP may grow before the next begins.
var ExportPartMax int64 = 15 << 20

// ExportState is how an export of a mailbox goes: mails done of all, the parts mailed, and how
// it ended.
type ExportState struct {
	Running  bool      `json:"running"`
	Done     int       `json:"done"`
	Total    int       `json:"total"`
	Parts    int       `json:"parts"`
	To       string    `json:"to"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
}

// ExportStatus is how the export of a mailbox goes, if there was one since the start.
func (f *Filter) ExportStatus(name string) (ExportState, bool) {
	f.exportMu.Lock()
	defer f.exportMu.Unlock()
	st, ok := f.exportBy[name]
	if !ok {
		return ExportState{}, false
	}
	return *st, true
}

// StartExport begins exporting a mailbox, in the background: checked first — the mailbox, an
// address to send to, the review's sender to send by — and one at a time per mailbox.
func (f *Filter) StartExport(name string) error {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return err
	}
	a, ok := cfg.Account(name)
	if !ok {
		return fmt.Errorf("no mailbox %q", name)
	}
	if _, err := mail.ParseAddress(a.User); err != nil {
		return errors.New("the mailbox's login is no mail address to send the export to")
	}
	if cfg.Report.Host == "" || cfg.Report.From == "" || cfg.Report.Password == "" {
		return errors.New("the export is mailed by the weekly review's sender: set up its address, server and password first")
	}
	f.exportMu.Lock()
	if st := f.exportBy[name]; st != nil && st.Running {
		f.exportMu.Unlock()
		return errors.New("an export of this mailbox is under way")
	}
	if f.exportBy == nil {
		f.exportBy = map[string]*ExportState{}
	}
	st := &ExportState{Running: true, To: a.User, Started: time.Now()}
	f.exportBy[name] = st
	f.exportMu.Unlock()
	go func() {
		err := f.export(cfg, a, st)
		f.exportMu.Lock()
		st.Running, st.Finished = false, time.Now()
		if err != nil {
			st.Error = err.Error()
		}
		f.exportMu.Unlock()
		if err != nil {
			f.Log.Printf("%s: export failed: %v", a.Name, err)
		} else {
			f.Log.Printf("%s: export of %d mail(s) mailed to %s in %d part(s)", a.Name, st.Done, a.User, st.Parts)
		}
	}()
	return nil
}

// export reads the mailbox into ZIP parts in a folder of its own, mails them, and removes them.
func (f *Filter) export(cfg *config.Config, a config.Account, st *ExportState) error {
	dir, err := os.MkdirTemp(f.Cfg.Dir(), "export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	z := &zipParts{dir: dir, max: ExportPartMax}
	names := map[string]bool{}
	err = mailbox.ExportAll(a, func(n int) {
		f.exportMu.Lock()
		st.Total = n
		f.exportMu.Unlock()
	}, func(m mailbox.Exported) error {
		if err := z.add(entryName(m, names), m.Date, m.Raw); err != nil {
			return err
		}
		f.exportMu.Lock()
		st.Done++
		f.exportMu.Unlock()
		return nil
	})
	if cerr := z.close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if len(z.files) == 0 {
		return errors.New("no mail to export")
	}
	stamp := time.Now().Format("2006-01-02")
	for i, file := range z.files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		name := fmt.Sprintf("%s-%s.zip", slug(a.Name), stamp)
		if len(z.files) > 1 {
			name = fmt.Sprintf("%s-%s-teil-%d-von-%d.zip", slug(a.Name), stamp, i+1, len(z.files))
		}
		msg := exportMessage(cfg.Report.From, a.User, a.Name, name, i+1, len(z.files), st.Done, data, time.Now())
		if err := sendMail(cfg.Report, a.User, msg); err != nil {
			return fmt.Errorf("part %d of %d: %w", i+1, len(z.files), err)
		}
		f.exportMu.Lock()
		st.Parts = i + 1
		f.exportMu.Unlock()
	}
	return nil
}

// zipParts is a ZIP written in parts: a new one begun once one has grown to max.
type zipParts struct {
	dir   string
	max   int64
	files []string
	file  *os.File
	w     *zip.Writer
	count *counter
}

type counter struct {
	f *os.File
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.f.Write(p)
	c.n += int64(n)
	return n, err
}

func (z *zipParts) add(name string, date time.Time, data []byte) error {
	if z.w != nil && z.count.n >= z.max {
		if err := z.close(); err != nil {
			return err
		}
	}
	if z.w == nil {
		path := filepath.Join(z.dir, fmt.Sprintf("part-%03d.zip", len(z.files)+1))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		z.file, z.count = file, &counter{f: file}
		z.w = zip.NewWriter(z.count)
		z.files = append(z.files, path)
	}
	h := &zip.FileHeader{Name: name, Method: zip.Deflate}
	if !date.IsZero() {
		h.Modified = date
	}
	w, err := z.w.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func (z *zipParts) close() error {
	if z.w == nil {
		return nil
	}
	err := z.w.Close()
	if cerr := z.file.Close(); err == nil {
		err = cerr
	}
	z.w, z.file = nil, nil
	return err
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} ._-]+`)

// slug is a name fit for a file: letters, digits, a few signs; spaces as hyphens.
func slug(s string) string {
	s = strings.TrimSpace(unsafeName.ReplaceAllString(s, ""))
	s = strings.Join(strings.Fields(s), "-")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s == "" {
		return "mail"
	}
	return s
}

// entryName is where a mail goes in the ZIP: its folder, then date, subject and UID — a name
// once only.
func entryName(m mailbox.Exported, taken map[string]bool) string {
	day := "undatiert"
	if !m.Date.IsZero() {
		day = m.Date.Format("2006-01-02")
	}
	folder := strings.Trim(strings.ReplaceAll(m.Folder, "\\", "/"), "/")
	name := fmt.Sprintf("%s/%s %s %d.eml", folder, day, slug(m.Subject), m.UID)
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s/%s %s %d-%d.eml", folder, day, slug(m.Subject), m.UID, i)
	}
	taken[name] = true
	return name
}

// exportMessage is the mail a part goes in: a few lines, and the ZIP attached.
func exportMessage(from, to, account, file string, part, parts, mails int, data []byte, now time.Time) []byte {
	var b bytes.Buffer
	boundary := "mmf-export-" + strconv.FormatInt(now.UnixNano(), 36)
	host := "mighty-mail-filter"
	if at := strings.LastIndex(from, "@"); at >= 0 {
		host = from[at+1:]
	}
	subject := "Export " + account
	if parts > 1 {
		subject += fmt.Sprintf(" — Teil %d von %d", part, parts)
	}
	header := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	header("From", (&mail.Address{Name: "mighty-mail-filter", Address: from}).String())
	header("To", (&mail.Address{Address: to}).String())
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", fmt.Sprintf("<export-%d@%s>", now.UnixNano(), host))
	header("MIME-Version", "1.0")
	header("Auto-Submitted", "auto-generated")
	header("Content-Type", fmt.Sprintf(`multipart/mixed; boundary="%s"`, boundary))
	b.WriteString("\r\n")
	text := fmt.Sprintf("Der Export des Postfachs %s: %d Mails aus allen Ordnern außer Papierkorb und Spam, als .eml-Dateien, ohne Anhänge – an ihrer Stelle steht, was es war.\r\n", account, mails)
	if parts > 1 {
		text += fmt.Sprintf("\r\nDies ist Teil %d von %d; jeder Teil ist eine ZIP-Datei für sich.\r\n", part, parts)
	}
	text += "\r\n-- \r\nmighty-mail-filter\r\n"
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, text)
	fmt.Fprintf(&b, "--%s\r\nContent-Type: application/zip; name=\"%s\"\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=\"%s\"\r\n\r\n", boundary, file, file)
	enc := base64.StdEncoding.EncodeToString(data)
	for i := 0; i < len(enc); i += 76 {
		b.WriteString(enc[i:min(i+76, len(enc))])
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes()
}

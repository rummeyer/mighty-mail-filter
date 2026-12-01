package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap"
)

// Attachments removed: a big mail kept without what makes it big. A mail on the server cannot be
// changed, so it is written anew without them — each replaced by a line saying what was there —
// beside the old one, and the old one goes to the trash: there until the trash is emptied, and
// brought back by the history's Rückgängig. All else of the mail is kept byte for byte: its
// headers, its text, its parts in their order. A signed or encrypted mail is left as it is:
// changed, it would no longer be what was signed.

// strippedHeader marks a mail written anew without its attachments.
const strippedHeader = "X-Mighty-Mail-Filter"

// Removed is an attachment taken out of a mail.
type Removed struct {
	Name string
	Type string
	Size int // as it was in the mail, encoded
}

// errSigned is a mail signed or encrypted: left as it is.
var errSigned = errors.New("signed or encrypted")

// stripAttachments is a mail without its attachments, and what was taken out; none taken out,
// the mail as it is. An attachment is a part to be saved (Content-Disposition: attachment), or
// one that is not text: a picture, a PDF, an archive; the text and HTML of the mail stay.
func stripAttachments(raw []byte, now time.Time) ([]byte, []Removed, error) {
	head, body, nl := splitHead(raw)
	h, err := readHeader(head)
	if err != nil {
		return nil, nil, err
	}
	ct, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if !strings.HasPrefix(ct, "multipart/") {
		return raw, nil, nil // all of it is the mail: nothing beside it to take out
	}
	var removed []Removed
	out, err := stripMultipart(body, ct, params, now, &removed)
	if err != nil || len(removed) == 0 {
		return raw, nil, err
	}
	var b bytes.Buffer
	b.WriteString(strippedHeader + ": attachments removed " + now.Format(time.RFC3339) + nl)
	b.Write(head)
	b.WriteString(nl)
	b.Write(out)
	return b.Bytes(), removed, nil
}

// splitHead parts a mail or a part at its first empty line: the header (without the empty line),
// the body, and the line ending it uses.
func splitHead(raw []byte) (head, body []byte, nl string) {
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		if j := bytes.Index(raw, []byte("\n\n")); j < 0 || j > i {
			return raw[:i+2], raw[i+4:], "\r\n"
		}
	}
	if j := bytes.Index(raw, []byte("\n\n")); j >= 0 {
		return raw[:j+1], raw[j+2:], "\n"
	}
	nl = "\r\n"
	if !bytes.Contains(raw, []byte("\r\n")) {
		nl = "\n"
	}
	return raw, nil, nl
}

// readHeader reads a header block.
func readHeader(head []byte) (textproto.MIMEHeader, error) {
	r := textproto.NewReader(bufio.NewReader(io.MultiReader(bytes.NewReader(head), strings.NewReader("\r\n"))))
	h, err := r.ReadMIMEHeader()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return h, nil
}

// stripMultipart is a multipart body with its attachments replaced, the rest as it was.
func stripMultipart(body []byte, ct string, params map[string]string, now time.Time, removed *[]Removed) ([]byte, error) {
	if ct == "multipart/signed" || ct == "multipart/encrypted" {
		return nil, errSigned
	}
	boundary := params["boundary"]
	if boundary == "" {
		return body, nil
	}
	delim := []byte("--" + boundary)
	// The delimiter lines: start and end of each, the line ending before belongs to the part.
	type line struct{ start, end int }
	var lines []line
	for pos := 0; pos < len(body); {
		end := bytes.IndexByte(body[pos:], '\n')
		if end < 0 {
			end = len(body)
		} else {
			end += pos + 1
		}
		if bytes.HasPrefix(body[pos:], delim) {
			lines = append(lines, line{pos, end})
			if bytes.HasPrefix(body[pos+len(delim):], []byte("--")) {
				break // the closing delimiter: the rest is the epilogue
			}
		}
		pos = end
	}
	if len(lines) < 2 {
		return body, nil
	}
	var b bytes.Buffer
	b.Write(body[:lines[0].end]) // the preamble and the first delimiter
	for i := 0; i+1 < len(lines); i++ {
		seg := body[lines[i].end:lines[i+1].start]
		ending := ""
		switch {
		case bytes.HasSuffix(seg, []byte("\r\n")):
			ending = "\r\n"
		case bytes.HasSuffix(seg, []byte("\n")):
			ending = "\n"
		}
		part, err := stripPart(seg[:len(seg)-len(ending)], now, removed)
		if err != nil {
			return nil, err
		}
		b.Write(part)
		b.WriteString(ending)
		b.Write(body[lines[i+1].start:lines[i+1].end])
	}
	b.Write(body[lines[len(lines)-1].end:]) // the epilogue
	return b.Bytes(), nil
}

// stripPart is a part as it was, its attachments taken out of it; or, an attachment itself, a
// short text in its place.
func stripPart(raw []byte, now time.Time, removed *[]Removed) ([]byte, error) {
	head, body, nl := splitHead(raw)
	h, err := readHeader(head)
	if err != nil {
		return raw, nil // not read: left as it is
	}
	ct, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || ct == "" {
		ct = "text/plain"
	}
	if strings.HasPrefix(ct, "multipart/") {
		out, err := stripMultipart(body, ct, params, now, removed)
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		b.Write(head)
		b.WriteString(nl)
		b.Write(out)
		return b.Bytes(), nil
	}
	disp, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	if !isAttachment(ct, disp) {
		return raw, nil
	}
	name := dparams["filename"]
	if name == "" {
		name = params["name"]
	}
	if d, err := new(mime.WordDecoder).DecodeHeader(name); err == nil {
		name = d
	}
	r := Removed{Name: name, Type: ct, Size: len(body)}
	*removed = append(*removed, r)
	return []byte(strings.Join([]string{
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
		"Content-Disposition: inline",
		"",
		removedNote(r, now),
	}, nl)), nil
}

// isAttachment says whether a part of a mail is an attachment: one to be saved, or not text.
// A mail attached is one; a report on a mail not delivered is text to read.
func isAttachment(ct, disp string) bool {
	if disp == "attachment" {
		return true
	}
	if strings.HasPrefix(ct, "text/") || ct == "message/delivery-status" || ct == "message/disposition-notification" {
		return false
	}
	return true
}

// removedNote is what stands in a mail for an attachment taken out.
func removedNote(r Removed, now time.Time) string {
	name := r.Name
	if name == "" {
		name = r.Type
	}
	return fmt.Sprintf("[Anhang entfernt am %s von mighty-mail-filter: %s, %s]", now.Format("02.01.2006"), name, sizeText(int64(r.Size)*3/4))
}

// Stripped is what removing attachments came to.
type Stripped struct {
	Done    int   `json:"done"`    // mails written anew without their attachments
	Freed   int64 `json:"freed"`   // bytes that go once the trash is emptied
	None    int   `json:"none"`    // mails without attachments
	Signed  int   `json:"signed"`  // signed or encrypted: left as they are
	Flagged int   `json:"flagged"` // flagged: left as they are
}

// StripEach takes the attachments out of the mails with the IDs: each written anew without
// them, the old one moved to the trash. step is told how many each mail took.
func (f *Filter) StripEach(ids []string, step func(int)) (Stripped, error) {
	var res Stripped
	cfg, err := f.cfg.read()
	if err != nil {
		return res, err
	}
	groups, keys := byPlace(f.byIDs(ids))
	var errs []error
	for _, k := range keys {
		a, ok := cfg.account(k.account)
		if !ok {
			continue
		}
		if err := f.stripFolder(a, k.folder, groups[k], &res, step); err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", a.Name, k.folder, err))
		}
	}
	if err := f.store.Save(); err != nil {
		errs = append(errs, err)
	}
	if res.Done > 0 {
		f.log.Printf("attachments removed from %d mail(s), %s once the trash is emptied", res.Done, sizeText(res.Freed))
		f.Wake()
	}
	return res, errors.Join(errs...)
}

// stripFolder takes the attachments out of mails of one folder.
func (f *Filter) stripFolder(a Account, folder string, mails []Mail, res *Stripped, step func(int)) error {
	_, trash, _, err := accountFolders(a)
	if err != nil {
		return err
	}
	if trash == "" {
		return fmt.Errorf("no trash folder found — set it in the settings")
	}
	if folder == trash {
		return nil
	}
	c, err := dial(a)
	if err != nil {
		return err
	}
	defer c.Logout()
	if _, err := c.Select(folder, false); err != nil {
		return err
	}
	now := time.Now()
	var done []Mail
	defer func() {
		f.history.Note(a.Name, folder, trash, "trash", whyAttachments, done)
		var gone []string
		for _, m := range done {
			gone = append(gone, m.ID)
		}
		f.store.MovedAway(gone)
	}()
	section := &imap.BodySectionName{Peek: true}
	for _, m := range mails {
		set := new(imap.SeqSet)
		set.AddNum(m.UID)
		msgs := make(chan *imap.Message, 1)
		if err := c.UidFetch(set, []imap.FetchItem{imap.FetchFlags, imap.FetchInternalDate, section.FetchItem()}, msgs); err != nil {
			return err
		}
		msg := <-msgs
		if step != nil {
			step(1)
		}
		if msg == nil {
			continue // gone from the folder meanwhile
		}
		if slices.Contains(msg.Flags, imap.FlaggedFlag) {
			res.Flagged++
			continue
		}
		lit := msg.GetBody(section)
		if lit == nil {
			continue
		}
		raw, err := io.ReadAll(lit)
		if err != nil {
			return err
		}
		out, removed, err := stripAttachments(raw, now)
		switch {
		case errors.Is(err, errSigned):
			res.Signed++
			continue
		case err != nil:
			return err
		case len(removed) == 0:
			res.None++
			continue
		}
		flags := slices.DeleteFunc(slices.Clone(msg.Flags), func(fl string) bool { return fl == imap.RecentFlag })
		if err := c.Append(folder, flags, msg.InternalDate, bytes.NewReader(out)); err != nil {
			return err
		}
		// Written anew: now the old one goes, to the trash.
		if err := moveSelected(c, []uint32{m.UID}, trash); err != nil {
			return err
		}
		done = append(done, m)
		res.Done++
		res.Freed += int64(len(raw) - len(out))
	}
	return nil
}

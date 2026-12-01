package mailbox

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/textproto"
	"strings"
	"time"
)

// Attachments removed: a big mail kept without what makes it big. A mail on the server cannot be
// changed, so it is written anew without them — each replaced by a line saying what was there —
// beside the old one, and the old one goes to the trash: there until the trash is emptied, and
// brought back by the history's Rückgängig. All else of the mail is kept byte for byte: its
// headers, its text, its parts in their order. A signed or encrypted mail is left as it is:
// changed, it would no longer be what was signed.

// strippedHeader marks a mail written anew without its attachments.
const StrippedHeader = "X-Mighty-Mail-Filter"

// Removed is an attachment taken out of a mail.
type Removed struct {
	Name string
	Type string
	Size int // as it was in the mail, encoded
}

// errSigned is a mail signed or encrypted: left as it is.
var ErrSigned = errors.New("signed or encrypted")

// stripAttachments is a mail without its attachments, and what was taken out; none taken out,
// the mail as it is. An attachment is a part to be saved (Content-Disposition: attachment), or
// one that is not text: a picture, a PDF, an archive; the text and HTML of the mail stay.
func StripAttachments(raw []byte, now time.Time) ([]byte, []Removed, error) {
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
	b.WriteString(StrippedHeader + ": attachments removed " + now.Format(time.RFC3339) + nl)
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
		return nil, ErrSigned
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
	return fmt.Sprintf("[Anhang entfernt am %s von mighty-mail-filter: %s, %s]", now.Format("02.01.2006"), name, SizeText(int64(r.Size)*3/4))
}

// sizeText is a size in bytes, short: 12,3 MB.
func SizeText(n int64) string {
	switch {
	case n >= 1e9:
		return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/1e9), ".", ",", 1)
	case n >= 1e6:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/1e6), ".", ",", 1)
	}
	return fmt.Sprintf("%d KB", max(1, (n+500)/1000))
}

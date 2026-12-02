package mailbox

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/charset"
)

// The mailboxes, by IMAP: their folders listed, a folder's mails read — the header and the
// beginning of the text, never more — and mails moved to the trash or the junk folder. Nothing
// is ever erased here: deleting is moving to the trash, as a mail program does.

// snippetBytes is how much of a mail's text is read: enough to tell what it is.
const snippetBytes = 6000

// snippetRunes is how much of it is kept, as plain text.
const snippetRunes = 1500

func init() { imap.CharsetReader = charset.Reader }

var wordDecoder = &mime.WordDecoder{CharsetReader: charset.Reader}

// decodeHeader is a header's text with its =?utf-8?…?= words decoded.
func decodeHeader(s string) string {
	if out, err := wordDecoder.DecodeHeader(s); err == nil {
		return out
	}
	return s
}

// imapTLS is the TLS the mailboxes are reached with: the system's roots; a test's own.
var ImapTLS *tls.Config

// dial logs in to a mailbox.
func Dial(a config.Account) (*client.Client, error) {
	addr := net.JoinHostPort(a.Host, strconv.Itoa(a.IMAPPort()))
	c, err := client.DialWithDialerTLS(&net.Dialer{Timeout: 20 * time.Second}, addr, ImapTLS)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", a.Name, err)
	}
	c.Timeout = 2 * time.Minute
	if err := c.Login(a.User, a.Password); err != nil {
		c.Logout()
		return nil, fmt.Errorf("%s: login: %w", a.Name, err)
	}
	return c, nil
}

// FolderInfo is a folder of a mailbox, and what the server marks it as.
type FolderInfo struct {
	Name  string `json:"name"`
	Trash bool   `json:"trash,omitempty"`
	Junk  bool   `json:"junk,omitempty"`
	Count int    `json:"count"` // mails in it, when counted (-1: the server would not say)
}

// listFolders are a mailbox's folders, sorted, INBOX first.
func listFolders(c *client.Client) ([]FolderInfo, error) {
	ch := make(chan *imap.MailboxInfo, 20)
	done := make(chan error, 1)
	go func() { done <- c.List("", "*", ch) }()
	var out []FolderInfo
	for info := range ch {
		if hasAttr(info.Attributes, imap.NoSelectAttr) {
			continue
		}
		out = append(out, FolderInfo{
			Name:  info.Name,
			Trash: hasAttr(info.Attributes, imap.TrashAttr),
			Junk:  hasAttr(info.Attributes, imap.JunkAttr),
		})
	}
	if err := <-done; err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Name == "INBOX") != (out[j].Name == "INBOX") {
			return out[i].Name == "INBOX"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func hasAttr(attrs []string, want string) bool {
	for _, a := range attrs {
		if strings.EqualFold(a, want) {
			return true
		}
	}
	return false
}

// special is the account's trash or junk folder: as set, else as the server marks it, else by
// its usual names.
func special(a config.Account, folders []FolderInfo, junk bool) (string, error) {
	set, names, what := a.Trash, config.TrashNames, "trash"
	if junk {
		set, names, what = a.Junk, config.JunkNames, "junk"
	}
	if set != "" {
		return set, nil
	}
	for _, f := range folders {
		if (junk && f.Junk) || (!junk && f.Trash) {
			return f.Name, nil
		}
	}
	for _, name := range names {
		for _, f := range folders {
			if strings.EqualFold(f.Name, name) {
				return f.Name, nil
			}
		}
	}
	return "", fmt.Errorf("%s: no %s folder found — set it in the settings", a.Name, what)
}

// syncAccount reads the account's folders: new mails since `since` added, those gone dropped.
// It says how many mails were new.
func SyncAccount(a config.Account, st *store.Store, since time.Time) (int, error) {
	c, err := Dial(a)
	if err != nil {
		return 0, err
	}
	defer c.Logout()
	added := 0
	var errs []error
	// Gone from a folder and new in another: moved by hand, between the junk folder and the rest.
	var leftJunk, leftOther, intoJunk, intoOther []store.Mail
	for _, folder := range a.FolderList() {
		gone, fresh, err := syncFolder(c, a, folder, st, since)
		added += len(fresh)
		if config.IsJunk(a, folder) {
			leftJunk, intoJunk = append(leftJunk, gone...), append(intoJunk, fresh...)
		} else {
			leftOther, intoOther = append(leftOther, gone...), append(intoOther, fresh...)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", a.Name, folder, err))
		}
	}
	if out, in, err := st.Moved(leftJunk, leftOther, intoJunk, intoOther); err != nil {
		errs = append(errs, err)
	} else {
		st.NoteMoved(out, in)
	}
	return added, errors.Join(errs...)
}

// syncFolder reads a folder's new mail: it says which mails known are gone from it, and which
// are new.
func syncFolder(c *client.Client, a config.Account, folder string, st *store.Store, since time.Time) ([]store.Mail, []store.Mail, error) {
	status, err := c.Select(folder, true)
	if err != nil {
		return nil, nil, err
	}
	st.SetFolder(a.Name, folder, store.FolderState{UIDValidity: status.UidValidity, Synced: time.Now()})
	criteria := imap.NewSearchCriteria()
	criteria.Since = since // zero: no limit, every mail
	// Not those marked deleted: moved away on a server without MOVE, waiting to be expunged —
	// read again, they would come back the moment they were deleted.
	criteria.WithoutFlags = []string{imap.DeletedFlag}
	uids, err := c.UidSearch(criteria)
	if err != nil {
		return nil, nil, err
	}
	present := map[uint32]bool{}
	for _, uid := range uids {
		present[uid] = true
	}
	gone := st.Keep(a.Name, folder, present, since)
	// Flagged or not as the server says now: set or taken back in the mail program since.
	fc := imap.NewSearchCriteria()
	fc.WithFlags = []string{imap.FlaggedFlag}
	if flagged, err := c.UidSearch(fc); err == nil {
		st.SetFlagged(a.Name, folder, flagged)
	}
	// Read or not as the server says now: read in the mail program since.
	uc := imap.NewSearchCriteria()
	uc.WithoutFlags = []string{imap.SeenFlag}
	if unseen, err := c.UidSearch(uc); err == nil {
		st.SetUnseen(a.Name, folder, unseen)
	}
	var got []store.Mail
	known := st.UIDs(a.Name, folder)
	var fresh []uint32
	for _, uid := range uids {
		if !known[uid] {
			fresh = append(fresh, uid)
		}
	}
	// The newest first: a long first read shows the latest mail soonest.
	sort.Slice(fresh, func(i, j int) bool { return fresh[i] > fresh[j] })
	added := 0
	for start := 0; start < len(fresh); start += 50 {
		chunk := fresh[start:min(start+50, len(fresh))]
		mails, err := fetchMails(c, a.Name, folder, status.UidValidity, chunk)
		if err != nil {
			return gone, got, err
		}
		st.Add(mails)
		added += len(mails)
		for _, m := range mails {
			got = append(got, *m)
		}
		if err := st.SaveSoon(); err != nil {
			return gone, got, err
		}
	}
	// Mails read before the list headers were: those read for them once, a few hundred at a time.
	var unchecked []uint32
	for _, m := range st.All(func(m *store.Mail) bool {
		return m.Account == a.Name && m.Folder == folder && (!m.ListChecked || !m.ListedChecked || !m.AuthChecked || !m.HeadChecked)
	}) {
		unchecked = append(unchecked, m.UID)
	}
	for start := 0; start < len(unchecked); start += 500 {
		chunk := unchecked[start:min(start+500, len(unchecked))]
		links, err := OneClicks(c, chunk)
		if err != nil {
			return gone, got, err
		}
		for _, uid := range chunk {
			info := links[uid]
			id := store.MailID(a.Name, folder, status.UidValidity, uid)
			st.Update(id, func(m *store.Mail) {
				m.Unsubscribe, m.ListChecked, m.Listed, m.ListedChecked = info.Link, true, info.listed, true
				m.Signed, m.AuthChecked = info.signed, true
			})
			st.SetHead(id, info.head, info.size)
		}
		if err := st.SaveSoon(); err != nil {
			return gone, got, err
		}
	}
	// Mails read before their attachments were counted: their structure read once, a few hundred
	// at a time.
	var uncounted []uint32
	for _, m := range st.All(func(m *store.Mail) bool { return m.Account == a.Name && m.Folder == folder && !m.PartsChecked }) {
		uncounted = append(uncounted, m.UID)
	}
	for start := 0; start < len(uncounted); start += 500 {
		chunk := uncounted[start:min(start+500, len(uncounted))]
		set := new(imap.SeqSet)
		set.AddNum(chunk...)
		ch := make(chan *imap.Message, len(chunk))
		if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchBodyStructure}, ch); err != nil {
			return gone, got, err
		}
		for msg := range ch {
			if msg.BodyStructure == nil {
				continue
			}
			n := AttachmentsIn(msg.BodyStructure)
			st.Update(store.MailID(a.Name, folder, status.UidValidity, msg.Uid), func(m *store.Mail) {
				m.Attachments, m.PartsChecked = n, true
			})
		}
		if err := st.SaveSoon(); err != nil {
			return gone, got, err
		}
	}
	return gone, got, nil
}

// AttachmentsIn counts the files attached to a mail, by its structure: a part to be saved
// (Content-Disposition: attachment), or one with a file name that is not text and not a picture
// of an HTML mail — those have a Content-ID, which the HTML shows them by. Inline too: Apple
// Mail sends a PDF or a photo so.
func AttachmentsIn(bs *imap.BodyStructure) int {
	n := 0
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		mime := strings.ToLower(part.MIMEType)
		if mime == "multipart" {
			return true
		}
		disp := strings.ToLower(part.Disposition)
		named := part.DispositionParams["filename"] != "" || part.Params["name"] != ""
		if disp == "attachment" || (named && mime != "text" && part.Id == "") {
			n++
			return false // a mail attached counts once, not with its own parts
		}
		return true
	})
	return n
}

// textPart is the part of a mail its text is read from: the first plain text, else HTML.
type textPart struct {
	path     string
	html     bool
	encoding string
	charset  string
}

// findText is the part a mail's text is read from: the first plain text, else the first HTML.
func findText(bs *imap.BodyStructure) (textPart, bool) {
	var plain, htm *textPart
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if part.MIMEType != "text" || strings.EqualFold(part.Disposition, "attachment") {
			return true
		}
		p := textPart{path: joinPath(path), encoding: strings.ToLower(part.Encoding), charset: part.Params["charset"]}
		switch strings.ToLower(part.MIMESubType) {
		case "plain":
			if plain == nil {
				plain = &p
			}
		case "html":
			if htm == nil {
				p.html = true
				htm = &p
			}
		}
		return true
	})
	if plain != nil {
		return *plain, true
	}
	if htm != nil {
		return *htm, true
	}
	return textPart{}, false
}

func joinPath(path []int) string {
	parts := make([]string, len(path))
	for i, n := range path {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ".")
}

func splitPath(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

// fetchMails reads mails' headers, then the beginning of their text, part by part.
func fetchMails(c *client.Client, account, folder string, validity uint32, uids []uint32) ([]*store.Mail, error) {
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	ch := make(chan *imap.Message, len(uids))
	if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchEnvelope, imap.FetchFlags, imap.FetchBodyStructure, imap.FetchRFC822Size, listSection.FetchItem()}, ch); err != nil {
		return nil, err
	}
	byUID := map[uint32]*store.Mail{}
	parts := map[string][]uint32{} // the text's part → the mails it is in
	texts := map[uint32]textPart{}
	var mails []*store.Mail
	for msg := range ch {
		if msg.Envelope == nil {
			continue
		}
		m := mailOf(msg, account, folder, validity)
		raw := listHeader(msg)
		m.Unsubscribe, m.ListChecked, m.Listed, m.ListedChecked = OneClick(raw), true, Listed(raw), true
		m.Signed, m.AuthChecked = signedBy(raw), true
		h := headOf(raw)
		m.MessageID, m.SPF, m.DMARC, m.Size, m.HeadChecked = h.MessageID, h.Spf, h.Dmarc, msg.Size, true
		byUID[msg.Uid] = m
		mails = append(mails, m)
		if msg.BodyStructure != nil {
			m.Attachments, m.PartsChecked = AttachmentsIn(msg.BodyStructure), true
			if p, ok := findText(msg.BodyStructure); ok {
				texts[msg.Uid] = p
				parts[p.path] = append(parts[p.path], msg.Uid)
			}
		}
	}
	for path, list := range parts {
		section := &imap.BodySectionName{BodyPartName: imap.BodyPartName{Path: splitPath(path)}, Peek: true, Partial: []int{0, snippetBytes}}
		set := new(imap.SeqSet)
		set.AddNum(list...)
		ch := make(chan *imap.Message, len(list))
		if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, section.FetchItem()}, ch); err != nil {
			return nil, err
		}
		for msg := range ch {
			m, ok := byUID[msg.Uid]
			if !ok {
				continue
			}
			for _, lit := range msg.Body {
				if lit == nil {
					continue
				}
				raw, _ := io.ReadAll(lit)
				m.Snippet = store.Cut(plainText(raw, texts[msg.Uid]), snippetRunes)
				break
			}
		}
	}
	return mails, nil
}

// mailOf is a mail as kept, from its envelope: sender, subject, date, seen.
func mailOf(msg *imap.Message, account, folder string, validity uint32) *store.Mail {
	env := msg.Envelope
	m := &store.Mail{
		ID: store.MailID(account, folder, validity, msg.Uid), Account: account, Folder: folder, UIDValidity: validity, UID: msg.Uid,
		Subject: strings.TrimSpace(decodeHeader(env.Subject)), Date: env.Date,
	}
	if len(env.From) > 0 {
		f := env.From[0]
		m.FromAddr = strings.ToLower(f.Address())
		m.From = strings.TrimSpace(decodeHeader(f.PersonalName))
		if m.From == "" {
			m.From = m.FromAddr
		}
	}
	if len(env.To) > 0 {
		m.To = strings.ToLower(env.To[0].Address())
	}
	for _, f := range msg.Flags {
		switch f {
		case imap.SeenFlag:
			m.Seen = true
		case imap.FlaggedFlag:
			m.Flagged = true
		}
	}
	if m.Date.IsZero() {
		m.Date = time.Now()
	}
	return m
}

var (
	reScript = regexp.MustCompile(`(?is)<(script|style|head)\b.*?</(script|style|head)>`)
	reBreak  = regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/li|/h[1-6])\b[^>]*>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpace  = regexp.MustCompile(`[ \t\r\f\v\x{00a0}\x{200b}\x{200c}\x{034f}]+`)
	reLines  = regexp.MustCompile(`\n\s*\n+`)
)

// plainText is a part's beginning as plain text: its transfer encoding undone, its charset made
// UTF-8, HTML made text.
// decoded is a part's content as UTF-8: its transfer encoding and charset undone.
func decoded(raw []byte, p textPart) string {
	data := raw
	switch p.encoding {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, raw)
		// Cut where it was: only whole groups of four decode.
		clean = clean[:len(clean)/4*4]
		if dec, err := base64.StdEncoding.DecodeString(string(clean)); err == nil {
			data = dec
		}
	case "quoted-printable":
		if dec, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(raw))); err == nil || len(dec) > 0 {
			data = dec
		}
	}
	if p.charset != "" && !strings.EqualFold(p.charset, "utf-8") && !strings.EqualFold(p.charset, "us-ascii") {
		if r, err := charset.Reader(p.charset, bytes.NewReader(data)); err == nil {
			if dec, err := io.ReadAll(r); err == nil {
				data = dec
			}
		}
	}
	return strings.ToValidUTF8(string(data), "")
}

// plainText is a part's text, decoded, HTML made plain, whitespace folded.
func plainText(raw []byte, p textPart) string {
	text := decoded(raw, p)
	if p.html {
		text = reScript.ReplaceAllString(text, " ")
		text = reBreak.ReplaceAllString(text, "\n")
		text = reTag.ReplaceAllString(text, " ")
		text = html.UnescapeString(text)
	}
	text = reSpace.ReplaceAllString(text, " ")
	text = strings.ReplaceAll(strings.ReplaceAll(text, " \n", "\n"), "\n ", "\n")
	text = reLines.ReplaceAllString(text, "\n")
	return strings.TrimSpace(text)
}

// maxViewBytes is the most of a mail's text read to show it whole.
const maxViewBytes = 2 << 20

// findHTML is a mail's HTML part, if it has one.
func findHTML(bs *imap.BodyStructure) (textPart, bool) {
	var found *textPart
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if found == nil && part.MIMEType == "text" && strings.EqualFold(part.MIMESubType, "html") && !strings.EqualFold(part.Disposition, "attachment") {
			found = &textPart{path: joinPath(path), html: true, encoding: strings.ToLower(part.Encoding), charset: part.Params["charset"]}
		}
		return true
	})
	if found == nil {
		return textPart{}, false
	}
	return *found, true
}

// mailText reads a mail's whole text, to show it: its HTML if it has any, else its plain text.
func MailText(a config.Account, m store.Mail) (text string, isHTML bool, err error) {
	c, err := Dial(a)
	if err != nil {
		return "", false, err
	}
	defer c.Logout()
	status, err := c.Select(m.Folder, true)
	if err != nil {
		return "", false, err
	}
	if status.UidValidity != m.UIDValidity {
		return "", false, errors.New("the folder changed since the mail was read")
	}
	set := new(imap.SeqSet)
	set.AddNum(m.UID)
	ch := make(chan *imap.Message, 1)
	if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchBodyStructure}, ch); err != nil {
		return "", false, err
	}
	msg := <-ch
	if msg == nil || msg.BodyStructure == nil {
		return "", false, errors.New("the mail is no longer there")
	}
	p, ok := findHTML(msg.BodyStructure)
	if !ok {
		if p, ok = findText(msg.BodyStructure); !ok {
			return "", false, nil
		}
	}
	section := &imap.BodySectionName{BodyPartName: imap.BodyPartName{Path: splitPath(p.path)}, Peek: true, Partial: []int{0, maxViewBytes}}
	ch = make(chan *imap.Message, 1)
	if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, section.FetchItem()}, ch); err != nil {
		return "", false, err
	}
	for msg := range ch {
		for _, lit := range msg.Body {
			if lit != nil {
				raw, _ := io.ReadAll(lit)
				return decoded(raw, p), p.html, nil
			}
		}
	}
	return "", false, nil
}

// moveSelected moves mails by UID from the folder selected.
func MoveSelected(c *client.Client, uids []uint32, dest string) error {
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	if ok, _ := c.Support("MOVE"); ok {
		// A server may say MOVE and refuse it: then as without it.
		if err := c.UidMove(set, dest); err == nil {
			return nil
		}
	}
	// Without MOVE: copied and marked deleted, but not expunged — that would erase whatever else
	// was marked deleted in the folder too. The mail program expunges it.
	if err := c.UidCopy(set, dest); err != nil {
		return err
	}
	return c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil)
}

// movePortion is how many mails are moved by one command: a server takes ten thousand at once
// for minutes without a word; in portions, how far it got can be shown.
const movePortion = 500

// moveMailsEach moves mails of one folder to another — the trash, the junk folder or back — a
// portion at a time over one connection, telling step (if not nil) how many each portion moved.
func MoveMailsEach(a config.Account, folder string, uids []uint32, dest string, step func(int)) error {
	if len(uids) == 0 {
		return nil
	}
	c, err := Dial(a)
	if err != nil {
		return err
	}
	defer c.Logout()
	if _, err := c.Select(folder, false); err != nil {
		return err
	}
	for start := 0; start < len(uids); start += movePortion {
		part := uids[start:min(start+movePortion, len(uids))]
		if err := MoveSelected(c, part, dest); err != nil {
			return err
		}
		if step != nil {
			step(len(part))
		}
	}
	return nil
}

// accountFolders are an account's folders, and its trash and junk as they would be used.
func AccountFolders(a config.Account) (folders []FolderInfo, trash, junk string, err error) {
	return foldersOf(a, false)
}

// accountFoldersCounted are an account's folders as accountFolders has them, each with how many
// mails it holds — by the server's count, over the same connection, no mail read.
func AccountFoldersCounted(a config.Account) (folders []FolderInfo, trash, junk string, err error) {
	return foldersOf(a, true)
}

// foldersOf lists an account's folders over one login, counted if asked, and finds its trash
// and junk folder among them.
func foldersOf(a config.Account, counted bool) (folders []FolderInfo, trash, junk string, err error) {
	folders, trash, junk, _, err = FoldersAndQuota(a, counted)
	return
}

// foldersAndQuota are the folders as foldersOf says, and how full the mailbox is, if the server
// says it.
func FoldersAndQuota(a config.Account, counted bool) (folders []FolderInfo, trash, junk string, quota *Quota, err error) {
	c, err := Dial(a)
	if err != nil {
		return nil, "", "", nil, err
	}
	defer c.Logout()
	folders, err = listFolders(c)
	if err != nil {
		return nil, "", "", nil, err
	}
	if counted {
		quota = quotaOf(c)
	}
	for i := range folders {
		if !counted {
			break
		}
		folders[i].Count = -1
		if st, err := c.Status(folders[i].Name, []imap.StatusItem{imap.StatusMessages}); err == nil {
			folders[i].Count = int(st.Messages)
		}
	}
	trash, _ = special(a, folders, false)
	junk, _ = special(a, folders, true)
	return folders, trash, junk, quota, nil
}

// emptyFolder erases every mail in a folder for good — the trash, when someone asks for it: each
// marked deleted, then expunged. It says how many.
func EmptyFolder(a config.Account, folder string) (int, error) {
	c, err := Dial(a)
	if err != nil {
		return 0, err
	}
	defer c.Logout()
	status, err := c.Select(folder, false)
	if err != nil {
		return 0, err
	}
	if status.Messages == 0 {
		return 0, nil
	}
	all := new(imap.SeqSet)
	all.AddRange(1, 0) // 1:*
	if err := c.Store(all, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil); err != nil {
		return 0, err
	}
	if err := c.Expunge(nil); err != nil {
		return 0, err
	}
	return int(status.Messages), nil
}

// folderCount is how many mails a folder holds, by the server's count.
func FolderCount(a config.Account, folder string) (int, error) {
	c, err := Dial(a)
	if err != nil {
		return 0, err
	}
	defer c.Logout()
	st, err := c.Status(folder, []imap.StatusItem{imap.StatusMessages})
	if err != nil {
		return 0, err
	}
	return int(st.Messages), nil
}

// moveFolderAll moves every mail of a folder to another, a portion at a time, telling step how
// far: the UIDs of the moved, in the folder they left.
func MoveFolderAll(a config.Account, folder, target string, step func(int)) ([]uint32, error) {
	c, err := Dial(a)
	if err != nil {
		return nil, err
	}
	if _, err := c.Select(folder, true); err != nil {
		c.Logout()
		return nil, err
	}
	uids, err := c.UidSearch(imap.NewSearchCriteria())
	c.Logout()
	if err != nil {
		return nil, err
	}
	return uids, MoveMailsEach(a, folder, uids, target, step)
}

// deleteEmptyFolder deletes a folder on the server — only when it holds no mail. Mails marked
// deleted in it — moved away on a server without MOVE — are expunged first: the folder goes
// anyway, and with it whatever it held.
func DeleteEmptyFolder(a config.Account, folder string) error {
	c, err := Dial(a)
	if err != nil {
		return err
	}
	defer c.Logout()
	if _, err := c.Select(folder, false); err != nil {
		return err
	}
	if err := c.Expunge(nil); err != nil {
		return err
	}
	if err := c.Close(); err != nil {
		return err
	}
	st, err := c.Status(folder, []imap.StatusItem{imap.StatusMessages})
	if err != nil {
		return err
	}
	if st.Messages != 0 {
		return fmt.Errorf("%s still holds %d mail(s) — not deleted", folder, st.Messages)
	}
	return c.Delete(folder)
}

// moveUnflagged moves mails as moveMailsEach does — to the trash or the junk folder — but leaves
// those flagged in the mail program where they are, as the server says right before: a mail
// someone flagged is not the filter's to take away. It says which it moved and which it kept.
func MoveUnflagged(a config.Account, folder string, uids []uint32, dest string, step func(int)) (moved, kept []uint32, err error) {
	if len(uids) == 0 {
		return nil, nil, nil
	}
	c, err := Dial(a)
	if err != nil {
		return nil, nil, err
	}
	defer c.Logout()
	if _, err := c.Select(folder, false); err != nil {
		return nil, nil, err
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	crit := imap.NewSearchCriteria()
	crit.Uid = set
	crit.WithFlags = []string{imap.FlaggedFlag}
	flagged, err := c.UidSearch(crit)
	if err != nil {
		return nil, nil, err
	}
	keep := map[uint32]bool{}
	for _, u := range flagged {
		keep[u] = true
	}
	for _, u := range uids {
		if keep[u] {
			kept = append(kept, u)
		} else {
			moved = append(moved, u)
		}
	}
	if len(kept) > 0 && step != nil {
		step(len(kept)) // counted as done: they stay
	}
	for start := 0; start < len(moved); start += movePortion {
		part := moved[start:min(start+movePortion, len(moved))]
		if err := MoveSelected(c, part, dest); err != nil {
			return moved[:start], kept, err
		}
		if step != nil {
			step(len(part))
		}
	}
	return moved, kept, nil
}

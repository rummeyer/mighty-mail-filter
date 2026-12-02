package mailbox

import (
	"io"
	"time"

	"github.com/emersion/go-imap"

	"mighty-mail-filter/internal/config"
)

// Exported is a mail as read for a backup: its folder, UID, flags, the date the server received
// it, its Message-ID, date and subject, and its source — without the attachments, if so asked:
// a line in place of each, saying what it was.
type Exported struct {
	Folder    string
	UID       uint32
	Flags     []string
	Received  time.Time // the server's internal date, which mail programs sort by
	MessageID string
	Date      time.Time
	Subject   string
	Raw       []byte
}

// exportChunk is how many mails are read at a time: one with big attachments is read whole.
const exportChunk = 20

// ExportAll reads every mail of a mailbox, folder by folder — not the trash and the junk folder —
// with its attachments or without. start says first which folders there are, empty ones too, and
// how many mails; each takes them one by one.
func ExportAll(a config.Account, attachments bool, start func(folders []string, total int), each func(Exported) error) error {
	c, err := Dial(a)
	if err != nil {
		return err
	}
	defer c.Logout()
	folders, err := listFolders(c)
	if err != nil {
		return err
	}
	trash, _ := special(a, folders, false)
	junk, _ := special(a, folders, true)
	var wanted []string
	n := 0
	for _, f := range folders {
		if f.Name == trash || f.Name == junk {
			continue
		}
		wanted = append(wanted, f.Name)
		if st, err := c.Status(f.Name, []imap.StatusItem{imap.StatusMessages}); err == nil {
			n += int(st.Messages)
		}
	}
	start(wanted, n)
	section := &imap.BodySectionName{Peek: true}
	items := []imap.FetchItem{imap.FetchUid, imap.FetchEnvelope, imap.FetchFlags, imap.FetchInternalDate, section.FetchItem()}
	for _, folder := range wanted {
		status, err := c.Select(folder, true)
		if err != nil {
			return err
		}
		for from := uint32(1); from <= status.Messages; from += exportChunk {
			set := new(imap.SeqSet)
			set.AddRange(from, min(from+exportChunk-1, status.Messages))
			ch := make(chan *imap.Message, exportChunk)
			done := make(chan error, 1)
			go func() { done <- c.Fetch(set, items, ch) }()
			var failed error
			for msg := range ch {
				if failed != nil {
					continue // drained, so that the fetch can end
				}
				body := msg.GetBody(section)
				if body == nil {
					continue
				}
				raw, _ := io.ReadAll(body)
				if !attachments {
					// A mail that cannot be taken apart stays as it is.
					if stripped, _, err := StripAttachments(raw, time.Now()); err == nil {
						raw = stripped
					}
				}
				e := Exported{Folder: folder, UID: msg.Uid, Received: msg.InternalDate, Date: msg.InternalDate, Raw: raw}
				for _, f := range msg.Flags {
					if f != imap.RecentFlag {
						e.Flags = append(e.Flags, f)
					}
				}
				if msg.Envelope != nil {
					e.Subject = decodeHeader(msg.Envelope.Subject)
					e.MessageID = msg.Envelope.MessageId
					if !msg.Envelope.Date.IsZero() {
						e.Date = msg.Envelope.Date
					}
				}
				failed = each(e)
			}
			if err := <-done; err != nil {
				return err
			}
			if failed != nil {
				return failed
			}
		}
	}
	return nil
}

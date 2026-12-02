package mailbox

import (
	"io"
	"time"

	"github.com/emersion/go-imap"

	"mighty-mail-filter/internal/config"
)

// Exported is a mail as read for an export: its folder, UID, date and subject, and its source
// without the attachments — a line in place of each, saying what it was.
type Exported struct {
	Folder  string
	UID     uint32
	Date    time.Time
	Subject string
	Raw     []byte
}

// exportChunk is how many mails are read at a time: one with big attachments is read whole
// before they are taken out.
const exportChunk = 20

// ExportAll reads every mail of a mailbox, folder by folder — not the trash and the junk folder —
// its attachments taken out. total says first how many there are; each takes them one by one.
func ExportAll(a config.Account, total func(int), each func(Exported) error) error {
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
	total(n)
	section := &imap.BodySectionName{Peek: true}
	for _, folder := range wanted {
		status, err := c.Select(folder, true)
		if err != nil {
			return err
		}
		for start := uint32(1); start <= status.Messages; start += exportChunk {
			set := new(imap.SeqSet)
			set.AddRange(start, min(start+exportChunk-1, status.Messages))
			ch := make(chan *imap.Message, exportChunk)
			done := make(chan error, 1)
			go func() {
				done <- c.Fetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchEnvelope, imap.FetchInternalDate, section.FetchItem()}, ch)
			}()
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
				// Without attachments; a mail that cannot be taken apart, as it is.
				if stripped, _, err := StripAttachments(raw, time.Now()); err == nil {
					raw = stripped
				}
				e := Exported{Folder: folder, UID: msg.Uid, Date: msg.InternalDate, Raw: raw}
				if msg.Envelope != nil {
					e.Subject = decodeHeader(msg.Envelope.Subject)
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

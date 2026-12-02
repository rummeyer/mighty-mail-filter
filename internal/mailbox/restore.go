package mailbox

import (
	"bytes"
	"strings"
	"time"

	"github.com/emersion/go-imap"

	"mighty-mail-filter/internal/config"
)

// Restoring a backup into a mailbox: its folders made where missing, its mails appended with
// their flags and the date the server received them — those there already, by Message-ID in the
// same folder, left out, so that restoring twice adds nothing.

// RestoreMail is a mail of a backup to put back: where, with what flags and date, and its source.
type RestoreMail struct {
	Folder    string
	Flags     []string
	Received  time.Time
	MessageID string
	Raw       []byte
}

// Restorer puts a backup into a mailbox, one login for all of it.
type Restorer struct {
	c       clientConn
	folders map[string]bool
	ids     map[string]map[string]bool // folder → Message-IDs in it
}

// clientConn is the IMAP client as the restorer uses it.
type clientConn interface {
	Create(name string) error
	Select(name string, readOnly bool) (*imap.MailboxStatus, error)
	Fetch(seqset *imap.SeqSet, items []imap.FetchItem, ch chan *imap.Message) error
	Append(mbox string, flags []string, date time.Time, msg imap.Literal) error
	Logout() error
}

// NewRestorer logs in to the mailbox to restore into.
func NewRestorer(a config.Account) (*Restorer, error) {
	c, err := Dial(a)
	if err != nil {
		return nil, err
	}
	folders, err := listFolders(c)
	if err != nil {
		c.Logout()
		return nil, err
	}
	r := &Restorer{c: c, folders: map[string]bool{}, ids: map[string]map[string]bool{}}
	for _, f := range folders {
		r.folders[f.Name] = true
	}
	return r, nil
}

// Close logs out.
func (r *Restorer) Close() { r.c.Logout() }

// Folder makes a folder where it is missing.
func (r *Restorer) Folder(name string) error {
	if name == "" || r.folders[name] || strings.EqualFold(name, "INBOX") {
		return nil
	}
	if err := r.c.Create(name); err != nil {
		return err
	}
	r.folders[name] = true
	return nil
}

// there are the Message-IDs of a folder's mails, read once.
func (r *Restorer) there(folder string) (map[string]bool, error) {
	if ids, ok := r.ids[folder]; ok {
		return ids, nil
	}
	ids := map[string]bool{}
	status, err := r.c.Select(folder, true)
	if err != nil {
		return nil, err
	}
	if status.Messages > 0 {
		set := new(imap.SeqSet)
		set.AddRange(1, status.Messages)
		ch := make(chan *imap.Message, 100)
		done := make(chan error, 1)
		go func() { done <- r.c.Fetch(set, []imap.FetchItem{imap.FetchEnvelope}, ch) }()
		for msg := range ch {
			if msg.Envelope != nil && msg.Envelope.MessageId != "" {
				ids[msg.Envelope.MessageId] = true
			}
		}
		if err := <-done; err != nil {
			return nil, err
		}
	}
	r.ids[folder] = ids
	return ids, nil
}

// Put appends a mail to its folder, made if missing; false if it was there already.
func (r *Restorer) Put(m RestoreMail) (bool, error) {
	if m.Folder == "" {
		m.Folder = "INBOX"
	}
	if err := r.Folder(m.Folder); err != nil {
		return false, err
	}
	ids, err := r.there(m.Folder)
	if err != nil {
		return false, err
	}
	if m.MessageID != "" && ids[m.MessageID] {
		return false, nil
	}
	if err := r.c.Append(m.Folder, m.Flags, m.Received, bytes.NewBuffer(m.Raw)); err != nil {
		return false, err
	}
	if m.MessageID != "" {
		ids[m.MessageID] = true
	}
	return true, nil
}

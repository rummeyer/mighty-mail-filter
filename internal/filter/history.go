package filter

import (
	"errors"
	"fmt"
	"time"

	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"

	"github.com/emersion/go-imap"
)

// findMoved finds the mails of a move again in the folder selected, by UID: by their Message-ID,
// else by sender, subject and day. Those not found are counted.
func findMoved(search func(*imap.SearchCriteria) ([]uint32, error), mails []store.Mail) (uids []uint32, found []store.Mail, notFound int, err error) {
	seen := map[uint32]bool{}
	for _, m := range mails {
		c := imap.NewSearchCriteria()
		if m.MessageID != "" {
			c.Header.Add("Message-ID", m.MessageID)
		} else {
			c.Header.Add("From", m.FromAddr)
			c.Header.Add("Subject", m.Subject)
			day := m.Date.Truncate(24 * time.Hour)
			c.SentSince, c.SentBefore = day.AddDate(0, 0, -1), day.AddDate(0, 0, 2)
		}
		got, err := search(c)
		if err != nil {
			return nil, nil, 0, err
		}
		took := false
		for _, u := range got {
			if !seen[u] {
				seen[u] = true
				uids = append(uids, u)
				took = true
			}
		}
		if took {
			found = append(found, m)
		} else {
			notFound++
		}
	}
	return uids, found, notFound, nil
}

// Undo moves the mails of a move back where they came from, as far as they are still where it
// put them; step is told how many each portion moved. Brought back, a mail is not taken away
// again by what took it: back from the junk folder it counts as no spam, back from the trash
// as one to keep. It says how many came back and how many were not found.
func (f *Filter) Undo(id int64, step func(int)) (back, notFound int, err error) {
	mv, ok := f.History.Get(id)
	if !ok {
		return 0, 0, errors.New("no such move")
	}
	if mv.Undone != nil {
		return 0, 0, errors.New("undone already")
	}
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, 0, err
	}
	a, ok := cfg.Account(mv.Account)
	if !ok {
		return 0, 0, fmt.Errorf("no mailbox %q", mv.Account)
	}
	c, err := mailbox.Dial(a)
	if err != nil {
		return 0, 0, err
	}
	defer c.Logout()
	// Attachments removed: the copies without them go when the mails with them come back.
	var copies []uint32
	if mv.Why == store.WhyAttachments {
		if _, err := c.Select(mv.From, false); err != nil {
			return 0, 0, err
		}
		copies, _, _, err = findMoved(func(sc *imap.SearchCriteria) ([]uint32, error) {
			sc.Header.Add(mailbox.StrippedHeader, "")
			return c.UidSearch(sc)
		}, mv.Mails)
		if err != nil {
			return 0, 0, err
		}
	}
	if _, err := c.Select(mv.To, false); err != nil {
		return 0, 0, err
	}
	uids, found, notFound, err := findMoved(c.UidSearch, mv.Mails)
	if err != nil {
		return 0, 0, err
	}
	if len(uids) > 0 {
		if err := mailbox.MoveSelected(c, uids, mv.From); err != nil {
			return 0, notFound, err
		}
	}
	if len(copies) > 0 && len(uids) > 0 {
		if _, err := c.Select(mv.From, false); err != nil {
			return len(found), notFound, err
		}
		if err := mailbox.MoveSelected(c, copies, mv.To); err != nil {
			return len(found), notFound, err
		}
	}
	if step != nil {
		step(len(mv.Mails))
	}
	f.Store.Restored(found, mv.Kind)
	if err := f.History.SetUndone(id, len(found), notFound); err != nil {
		return len(found), notFound, err
	}
	f.Log.Printf("%s: undone, %d mail(s) back from %s to %s, %d not found", mv.Account, len(found), mv.To, mv.From, notFound)
	f.Wake()
	return len(found), notFound, nil
}

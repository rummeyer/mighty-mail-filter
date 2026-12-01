package filter

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"

	"github.com/emersion/go-imap"
)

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
	cfg, err := f.Cfg.Read()
	if err != nil {
		return res, err
	}
	groups, keys := byPlace(f.byIDs(ids))
	var errs []error
	for _, k := range keys {
		a, ok := cfg.Account(k.account)
		if !ok {
			continue
		}
		if err := f.stripFolder(a, k.folder, groups[k], &res, step); err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", a.Name, k.folder, err))
		}
	}
	if err := f.Store.Save(); err != nil {
		errs = append(errs, err)
	}
	if res.Done > 0 {
		f.Log.Printf("attachments removed from %d mail(s), %s once the trash is emptied", res.Done, mailbox.SizeText(res.Freed))
		f.Wake()
	}
	return res, errors.Join(errs...)
}

// stripFolder takes the attachments out of mails of one folder.
func (f *Filter) stripFolder(a config.Account, folder string, mails []store.Mail, res *Stripped, step func(int)) error {
	_, trash, _, err := mailbox.AccountFolders(a)
	if err != nil {
		return err
	}
	if trash == "" {
		return fmt.Errorf("no trash folder found — set it in the settings")
	}
	if folder == trash {
		return nil
	}
	c, err := mailbox.Dial(a)
	if err != nil {
		return err
	}
	defer c.Logout()
	if _, err := c.Select(folder, false); err != nil {
		return err
	}
	now := time.Now()
	var done []store.Mail
	defer func() {
		f.History.Note(a.Name, folder, trash, "trash", store.WhyAttachments, done)
		var gone []string
		for _, m := range done {
			gone = append(gone, m.ID)
		}
		f.Store.MovedAway(gone)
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
		out, removed, err := mailbox.StripAttachments(raw, now)
		switch {
		case errors.Is(err, mailbox.ErrSigned):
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
		if err := mailbox.MoveSelected(c, []uint32{m.UID}, trash); err != nil {
			return err
		}
		done = append(done, m)
		res.Done++
		res.Freed += int64(len(raw) - len(out))
	}
	return nil
}

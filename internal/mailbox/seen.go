package mailbox

import (
	"github.com/emersion/go-imap"

	"mighty-mail-filter/internal/config"
)

// MarkSeen marks mails of a folder read, by their UIDs — as a mail program does when one is
// opened. The folder changed since (another UIDVALIDITY): nothing marked.
func MarkSeen(a config.Account, folder string, validity uint32, uids []uint32) error {
	if len(uids) == 0 {
		return nil
	}
	c, err := Dial(a)
	if err != nil {
		return err
	}
	defer c.Logout()
	status, err := c.Select(folder, false)
	if err != nil {
		return err
	}
	if status.UidValidity != validity {
		return nil
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	return c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.SeenFlag}, nil)
}

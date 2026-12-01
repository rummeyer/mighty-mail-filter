package config

import (
	"slices"
	"strings"

	"mighty-mail-filter/internal/store"
)

// Names folders often go by, where the server does not mark them.
var (
	TrashNames = []string{"Trash", "Deleted Messages", "Deleted Items", "Papierkorb", "Gelöschte Objekte", "Gelöschte Elemente", "INBOX.Trash", "[Gmail]/Trash", "[Gmail]/Papierkorb"}
	JunkNames  = []string{"Junk", "Spam", "Junk E-mail", "Junk-E-Mail", "INBOX.Junk", "INBOX.Spam", "[Gmail]/Spam"}
)

// isJunk says whether a folder is the account's junk folder: as set, or by its usual name — no
// login needed. isTrash the same for the trash.
func IsJunk(a Account, folder string) bool { return named(folder, a.Junk, JunkNames) }

func IsTrash(a Account, folder string) bool { return named(folder, a.Trash, TrashNames) }

func named(folder, set string, names []string) bool {
	if set != "" {
		return folder == set
	}
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, folder) })
}

// inJunk says by its name whether a mail's folder is its account's junk or trash folder.
func InJunk(cfg *Config, m *store.Mail) bool {
	a, _ := cfg.Account(m.Account)
	return IsJunk(a, m.Folder) || IsTrash(a, m.Folder)
}

// inJunkFolder says by its name whether a mail is in its account's junk folder (not the trash).
func InJunkFolder(cfg *Config, m *store.Mail) bool {
	a, _ := cfg.Account(m.Account)
	return IsJunk(a, m.Folder)
}

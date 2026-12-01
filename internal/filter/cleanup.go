package filter

import (
	"slices"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// The Aufräumen tab: who sends the most, the biggest mails, and the history of moves, each move
// to be undone.

// maxSenders is how many senders the list of the loudest shows.
const MaxSenders = 100

// maxBig is how many of the biggest mails are listed.
const MaxBig = 200

// Sender is one sender's mail where it arrived — not in the junk folder or the trash — counted:
// a company by its registered domain, else (an address at a mail provider) by the address.
type Sender struct {
	Key         string    `json:"key"`  // "@shop.example" or the address: what a rule is made of
	Name        string    `json:"name"` // the name it signs with most
	Count       int       `json:"count"`
	Unread      int       `json:"unread"`
	Bytes       int64     `json:"bytes"`
	Latest      time.Time `json:"latest"`
	Unsubscribe bool      `json:"unsubscribe"` // one of its mails can be left in one click
	Taught      string    `json:"taught,omitempty"`
	IDs         []string  `json:"ids"`
}

// senderKey is what a sender is counted by: its registered domain, or its address where anyone
// can have one.
func senderKey(addr string) string {
	if d := store.VouchDomain(addr); d != "" {
		return "@" + d
	}
	return strings.ToLower(addr)
}

// loudest are the senders with the most mail where it arrived, the most first; of one mailbox,
// or of all.
func Loudest(cfg *config.Config, mails []store.Mail, taught map[string]string, n int) []Sender {
	by := map[string]*Sender{}
	names := map[string]map[string]int{}
	for _, m := range mails {
		if config.InJunk(cfg, &m) || m.FromAddr == "" {
			continue
		}
		key := senderKey(m.FromAddr)
		s := by[key]
		if s == nil {
			s = &Sender{Key: key, Taught: taught[key]}
			by[key] = s
			names[key] = map[string]int{}
		}
		s.Count++
		if !m.Seen {
			s.Unread++
		}
		s.Bytes += int64(m.Size)
		if m.Date.After(s.Latest) {
			s.Latest = m.Date
		}
		s.Unsubscribe = s.Unsubscribe || m.Unsubscribe != ""
		s.IDs = append(s.IDs, m.ID)
		names[key][m.From]++
	}
	out := make([]Sender, 0, len(by))
	for key, s := range by {
		best := 0
		for name, c := range names[key] {
			if c > best || (c == best && name < s.Name) {
				s.Name, best = name, c
			}
		}
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b Sender) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Key, b.Key)
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// biggest are the largest mails not in the trash, the largest first.
func Biggest(cfg *config.Config, mails []store.Mail, n int) []store.Mail {
	a := func(m *store.Mail) bool {
		acc, _ := cfg.Account(m.Account)
		return !config.IsTrash(acc, m.Folder) && m.Size > 0
	}
	var out []store.Mail
	for _, m := range mails {
		if a(&m) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(x, y store.Mail) int {
		if x.Size != y.Size {
			if x.Size > y.Size {
				return -1
			}
			return 1
		}
		return y.Date.Compare(x.Date)
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

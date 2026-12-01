package main

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The Aufräumen tab: who sends the most, the biggest mails, and the history of moves, each move
// to be undone.

// maxSenders is how many senders the list of the loudest shows.
const maxSenders = 100

// maxBig is how many of the biggest mails are listed.
const maxBig = 200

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
	if d := vouchDomain(addr); d != "" {
		return "@" + d
	}
	return strings.ToLower(addr)
}

// loudest are the senders with the most mail where it arrived, the most first; of one mailbox,
// or of all.
func loudest(cfg *Config, mails []Mail, taught map[string]string, n int) []Sender {
	by := map[string]*Sender{}
	names := map[string]map[string]int{}
	for _, m := range mails {
		if inJunk(cfg, &m) || m.FromAddr == "" {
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
func biggest(cfg *Config, mails []Mail, n int) []Mail {
	a := func(m *Mail) bool {
		acc, _ := cfg.account(m.Account)
		return !isTrash(acc, m.Folder) && m.Size > 0
	}
	var out []Mail
	for _, m := range mails {
		if a(&m) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(x, y Mail) int {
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

// ofAccount are the mails of the mailbox the page picked (?account=), or all — of one not an
// admin, those of the mailbox given them, whatever the page picked.
func (s *server) ofAccount(r *http.Request, mails []Mail) []Mail {
	name := r.URL.Query().Get("account")
	if held := s.scope(r); held != "" {
		name = held
	}
	if name == "" {
		return mails
	}
	return slices.DeleteFunc(mails, func(m Mail) bool { return m.Account != name })
}

// senderList is the loudest senders.
func (s *server) senderList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	mails := s.ofAccount(r, s.store.All(func(*Mail) bool { return true }))
	reply(w, map[string]any{"senders": loudest(cfg, mails, s.store.Learned().Senders, maxSenders)})
}

// bigList is the biggest mails, and how much all mail read takes.
func (s *server) bigList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	mails := s.ofAccount(r, s.store.All(func(*Mail) bool { return true }))
	var total int64
	for _, m := range mails {
		total += int64(m.Size)
	}
	reply(w, map[string]any{"mails": nonNil(brief(biggest(cfg, mails, maxBig))), "total": total})
}

// MoveOut is a move as the page lists it: how many, and the first few, not all its mails.
type MoveOut struct {
	Move
	Count  int    `json:"count"`
	Sample []Mail `json:"sample"`
}

// historyList is the moves of the history, the latest first, of the mailbox picked or all.
func (s *server) historyList(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("account")
	if held := s.scope(r); held != "" {
		name = held
	}
	out := []MoveOut{}
	for _, mv := range s.filter.history.Since(time.Now().AddDate(0, 0, -historyDays)) {
		if name != "" && mv.Account != name {
			continue
		}
		o := MoveOut{Move: mv, Count: len(mv.Mails)}
		o.Sample = mv.Mails[:min(3, len(mv.Mails))]
		o.Mails = nil
		out = append(out, o)
	}
	reply(w, map[string]any{"moves": out})
}

// undo undoes a move of the history as a long action of its own.
func (s *server) undo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if !read(w, r, &in) {
		return
	}
	id, err := strconv.ParseInt(in.ID, 10, 64)
	mv, ok := s.filter.history.Get(id)
	if held := s.scope(r); held != "" && mv.Account != held {
		ok = false
	}
	if err != nil || !ok {
		fail(w, http.StatusNotFound, errors.New(say(r, "Diese Aktion gibt es nicht mehr", "This action is gone")))
		return
	}
	s.startWork(w, r, say(r, "Rückgängig machen", "Undoing"), len(mv.Mails), func(step func(int)) (any, error) {
		back, notFound, err := s.filter.Undo(id, step)
		return map[string]int{"back": back, "notFound": notFound}, err
	})
}

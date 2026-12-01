package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/emersion/go-imap"
)

// The history: every move the filter makes — to the trash, the junk folder, back to the inbox,
// on its own or at a press — kept with the mails it moved, to look back on, for the weekly
// review, and to undo. Undoing finds each mail again in the folder it went to by its Message-ID
// and moves it back; one that is gone from there — the trash emptied — cannot come back.

// historyDays is how long a move is kept in the history.
const historyDays = 60

// maxHistory is how many moves are kept at the most.
const maxHistory = 500

// Why a move was made, as kept: on its own …
const (
	whyTaughtSpam = "taught-spam" // a sender taught as spam: to the junk folder
	whyTaughtHam  = "taught-ham"  // a sender taught as wanted: out of the junk folder
	whyCoupons    = "coupons"     // expired coupons
	whyAutomails  = "automails"   // old automails
	whyAISpam     = "ai-spam"     // what the AI took for spam
	whyPhish      = "phish"       // a faked sender, found before the AI looked
)

// … and at a press.
const (
	whyDelete = "delete" // deleted
	whySpam   = "spam"   // marked as spam
	whyHam    = "ham"    // marked as not spam, out of the junk folder
	// attachments removed: the old mail to the trash, written anew without them
	whyAttachments = "attachments"
)

// byItself says whether a move was the filter's own, not someone's at a press.
func byItself(why string) bool {
	return why == whyTaughtSpam || why == whyTaughtHam || why == whyCoupons || why == whyAutomails || why == whyAISpam || why == whyPhish
}

// Move is one move of mails from one folder to another, as kept in the history.
type Move struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Account string    `json:"account"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Kind    string    `json:"kind"` // "trash", "junk" or "inbox": where they went
	Why     string    `json:"why"`
	Auto    bool      `json:"auto"`
	Mails   []Mail    `json:"mails"` // as they were, without their text
	// Undone: when, and how many were found and moved back; NotFound those no longer there.
	Undone   *time.Time `json:"undone,omitempty"`
	Back     int        `json:"back,omitempty"`
	NotFound int        `json:"notFound,omitempty"`
}

// History is the moves made, the latest last, kept beside the index.
type History struct {
	mu    sync.Mutex
	path  string
	moves []Move
	last  int64
}

// openHistory reads the history kept in dir; none yet is an empty one.
func openHistory(dir string) (*History, error) {
	h := &History{path: filepath.Join(dir, "mighty-mail-filter-history.json")}
	if err := readJSON(h.path, &h.moves); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, m := range h.moves {
		h.last = max(h.last, m.ID)
	}
	return h, nil
}

// Note keeps a move made, if it moved any; old ones go.
func (h *History) Note(account, from, to, kind, why string, mails []Mail) {
	if h == nil || len(mails) == 0 {
		return
	}
	kept := make([]Mail, len(mails))
	for i, m := range mails {
		m.Snippet = ""
		kept[i] = m
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = max(h.last+1, time.Now().UnixMilli())
	h.moves = append(h.moves, Move{ID: h.last, At: time.Now(), Account: account, From: from, To: to, Kind: kind, Why: why, Auto: byItself(why), Mails: kept})
	h.trim()
	_ = writeJSON(h.path, h.moves)
}

// trim drops moves older than historyDays, and the oldest beyond maxHistory.
func (h *History) trim() {
	cutoff := time.Now().AddDate(0, 0, -historyDays)
	h.moves = slices.DeleteFunc(h.moves, func(m Move) bool { return m.At.Before(cutoff) })
	if len(h.moves) > maxHistory {
		h.moves = h.moves[len(h.moves)-maxHistory:]
	}
}

// Rename gives a mailbox's moves its new name.
func (h *History) Rename(old, name string) {
	if h == nil || old == "" || old == name {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.moves {
		if h.moves[i].Account == old {
			h.moves[i].Account = name
			for j := range h.moves[i].Mails {
				m := &h.moves[i].Mails[j]
				m.Account, m.ID = name, mailID(name, m.Folder, m.UIDValidity, m.UID)
			}
		}
	}
	_ = writeJSON(h.path, h.moves)
}

// Since are the moves made since t, the latest first; brief leaves out the mails, counting them.
func (h *History) Since(t time.Time) []Move {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Move
	for i := len(h.moves) - 1; i >= 0; i-- {
		if m := h.moves[i]; !m.At.Before(t) {
			out = append(out, m)
		}
	}
	return out
}

// Get is a copy of the move with the ID.
func (h *History) Get(id int64) (Move, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.moves {
		if m.ID == id {
			return m, true
		}
	}
	return Move{}, false
}

// SetUndone notes a move undone: how many came back, how many were not found.
func (h *History) SetUndone(id int64, back, notFound int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.moves {
		if h.moves[i].ID == id {
			now := time.Now()
			h.moves[i].Undone, h.moves[i].Back, h.moves[i].NotFound = &now, back, notFound
			return writeJSON(h.path, h.moves)
		}
	}
	return errors.New("no such move")
}

// findMoved finds the mails of a move again in the folder selected, by UID: by their Message-ID,
// else by sender, subject and day. Those not found are counted.
func findMoved(search func(*imap.SearchCriteria) ([]uint32, error), mails []Mail) (uids []uint32, found []Mail, notFound int, err error) {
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
	mv, ok := f.history.Get(id)
	if !ok {
		return 0, 0, errors.New("no such move")
	}
	if mv.Undone != nil {
		return 0, 0, errors.New("undone already")
	}
	cfg, err := f.cfg.read()
	if err != nil {
		return 0, 0, err
	}
	a, ok := cfg.account(mv.Account)
	if !ok {
		return 0, 0, fmt.Errorf("no mailbox %q", mv.Account)
	}
	c, err := dial(a)
	if err != nil {
		return 0, 0, err
	}
	defer c.Logout()
	// Attachments removed: the copies without them go when the mails with them come back.
	var copies []uint32
	if mv.Why == whyAttachments {
		if _, err := c.Select(mv.From, false); err != nil {
			return 0, 0, err
		}
		copies, _, _, err = findMoved(func(sc *imap.SearchCriteria) ([]uint32, error) {
			sc.Header.Add(strippedHeader, "")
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
		if err := moveSelected(c, uids, mv.From); err != nil {
			return 0, notFound, err
		}
	}
	if len(copies) > 0 && len(uids) > 0 {
		if _, err := c.Select(mv.From, false); err != nil {
			return len(found), notFound, err
		}
		if err := moveSelected(c, copies, mv.To); err != nil {
			return len(found), notFound, err
		}
	}
	if step != nil {
		step(len(mv.Mails))
	}
	f.store.Restored(found, mv.Kind)
	if err := f.history.SetUndone(id, len(found), notFound); err != nil {
		return len(found), notFound, err
	}
	f.log.Printf("%s: undone, %d mail(s) back from %s to %s, %d not found", mv.Account, len(found), mv.To, mv.From, notFound)
	f.Wake()
	return len(found), notFound, nil
}

// restoredKeep is what a mail brought back from the trash keeps as its reason to be kept.
const restoredKeep = "restored"

// Restored notes mails brought back by undoing a move, for when they are read again where they
// came from: sorted as they were — and not taken away again by what took them. From the junk
// folder they count as no spam, from the trash as to keep; back to the junk folder, as spam.
func (s *Store) Restored(mails []Mail, kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.carry == nil {
		s.carry = map[string]carried{}
	}
	now := time.Now()
	for _, m := range mails {
		switch kind {
		case "junk":
			m.Marked = "ham"
		case "trash":
			m.Keep = restoredKeep
		case "inbox":
			m.Marked = "spam"
		}
		s.carry[moveKey(m)] = carried{Mail: m, At: now}
	}
	_ = s.saveIndex()
}

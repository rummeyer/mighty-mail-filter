package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// The history: every move the filter makes — to the trash, the junk folder, back to the inbox,
// on its own or at a press — kept with the mails it moved, to look back on, for the weekly
// review, and to undo. Undoing finds each mail again in the folder it went to by its Message-ID
// and moves it back; one that is gone from there — the trash emptied — cannot come back.

// historyDays is how long a move is kept in the history.
const HistoryDays = 60

// maxHistory is how many moves are kept at the most.
const maxHistory = 500

// Why a move was made, as kept: on its own …
const (
	WhyTaughtSpam = "taught-spam" // a sender taught as spam: to the junk folder
	WhyTaughtHam  = "taught-ham"  // a sender taught as wanted: out of the junk folder
	WhyCoupons    = "coupons"     // expired coupons
	WhyAutomails  = "automails"   // old automails
	WhyParcels    = "parcels"     // a parcel's mails before its newest
	WhyCodes      = "codes"       // verification and one-time codes, read and an hour old
	WhyReviews    = "reviews"     // the filter's own reviews and digests, read, a newer one there
	WhyAISpam     = "ai-spam"     // what the AI took for spam
	WhyPhish      = "phish"       // a faked sender, found before the AI looked
)

// … and at a press.
const (
	WhyDelete = "delete" // deleted
	WhySpam   = "spam"   // marked as spam
	WhyHam    = "ham"    // marked as not spam, out of the junk folder
	// attachments removed: the old mail to the trash, written anew without them
	WhyAttachments = "attachments"
)

// byItself says whether a move was the filter's own, not someone's at a press.
func ByItself(why string) bool {
	return why == WhyTaughtSpam || why == WhyTaughtHam || why == WhyCoupons || why == WhyAutomails || why == WhyAISpam || why == WhyPhish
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
	Path  string
	Moves []Move
	last  int64
}

// openHistory reads the history kept in dir; none yet is an empty one.
func OpenHistory(dir string) (*History, error) {
	h := &History{Path: filepath.Join(dir, "mighty-mail-filter-history.json")}
	if err := ReadJSON(h.Path, &h.Moves); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, m := range h.Moves {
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
	h.Moves = append(h.Moves, Move{ID: h.last, At: time.Now(), Account: account, From: from, To: to, Kind: kind, Why: why, Auto: ByItself(why), Mails: kept})
	h.trim()
	_ = WriteJSON(h.Path, h.Moves)
}

// trim drops moves older than historyDays, and the oldest beyond maxHistory.
func (h *History) trim() {
	cutoff := time.Now().AddDate(0, 0, -HistoryDays)
	h.Moves = slices.DeleteFunc(h.Moves, func(m Move) bool { return m.At.Before(cutoff) })
	if len(h.Moves) > maxHistory {
		h.Moves = h.Moves[len(h.Moves)-maxHistory:]
	}
}

// Rename gives a mailbox's moves its new name.
func (h *History) Rename(old, name string) {
	if h == nil || old == "" || old == name {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.Moves {
		if h.Moves[i].Account == old {
			h.Moves[i].Account = name
			for j := range h.Moves[i].Mails {
				m := &h.Moves[i].Mails[j]
				m.Account, m.ID = name, MailID(name, m.Folder, m.UIDValidity, m.UID)
			}
		}
	}
	_ = WriteJSON(h.Path, h.Moves)
}

// Since are the moves made since t, the latest first; brief leaves out the mails, counting them.
func (h *History) Since(t time.Time) []Move {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Move
	for i := len(h.Moves) - 1; i >= 0; i-- {
		if m := h.Moves[i]; !m.At.Before(t) {
			out = append(out, m)
		}
	}
	return out
}

// Get is a copy of the move with the ID.
func (h *History) Get(id int64) (Move, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.Moves {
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
	for i := range h.Moves {
		if h.Moves[i].ID == id {
			now := time.Now()
			h.Moves[i].Undone, h.Moves[i].Back, h.Moves[i].NotFound = &now, back, notFound
			return WriteJSON(h.Path, h.Moves)
		}
	}
	return errors.New("no such move")
}

// restoredKeep is what a mail brought back from the trash keeps as its reason to be kept.
const RestoredKeep = "restored"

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
			m.Keep = RestoredKeep
		case "inbox":
			m.Marked = "spam"
		}
		s.carry[moveKey(m)] = carried{Mail: m, At: now}
	}
	_ = s.saveIndex()
}

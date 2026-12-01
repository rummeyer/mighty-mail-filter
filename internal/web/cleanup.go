package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"mighty-mail-filter/internal/filter"
	"mighty-mail-filter/internal/store"
)

// ofAccount are the mails of the mailbox the page picked (?account=), or all — of one not an
// admin, those of the mailbox given them, whatever the page picked.
func (s *server) ofAccount(r *http.Request, mails []store.Mail) []store.Mail {
	name := r.URL.Query().Get("account")
	if held := s.scope(r); held != "" {
		name = held
	}
	if name == "" {
		return mails
	}
	return slices.DeleteFunc(mails, func(m store.Mail) bool { return m.Account != name })
}

// senderList is the loudest senders.
func (s *server) senderList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	mails := s.ofAccount(r, s.store.All(func(*store.Mail) bool { return true }))
	reply(w, map[string]any{"senders": filter.Loudest(cfg, mails, s.store.Learned().Senders, filter.MaxSenders)})
}

// bigList is the biggest mails, and how much all mail read takes.
func (s *server) bigList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	mails := s.ofAccount(r, s.store.All(func(*store.Mail) bool { return true }))
	var total int64
	for _, m := range mails {
		total += int64(m.Size)
	}
	reply(w, map[string]any{"mails": nonNil(brief(filter.Biggest(cfg, mails, filter.MaxBig))), "total": total})
}

// MoveOut is a move as the page lists it: how many, and the first few, not all its mails.
type MoveOut struct {
	store.Move
	Count  int          `json:"count"`
	Sample []store.Mail `json:"sample"`
}

// historyList is the moves of the history, the latest first, of the mailbox picked or all.
func (s *server) historyList(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("account")
	if held := s.scope(r); held != "" {
		name = held
	}
	out := []MoveOut{}
	for _, mv := range s.filter.History.Since(time.Now().AddDate(0, 0, -store.HistoryDays)) {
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
	mv, ok := s.filter.History.Get(id)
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

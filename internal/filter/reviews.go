package filter

import (
	"strings"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// The filter's own mails — the weekly review and the daily digest: each mailbox keeps only the
// newest of each, the older ones go to the trash once read. Never one unread or flagged.

// reviewKind says which of the filter's own mails it is: "review", "digest" or "" for any other.
// Known by its sender, the review's address, and its Message-ID — or, before that was read, its
// subject.
func reviewKind(cfg *config.Config, m store.Mail) string {
	from := strings.TrimSpace(cfg.Report.From)
	if from == "" || !strings.EqualFold(strings.TrimSpace(m.FromAddr), from) {
		return ""
	}
	switch id := strings.TrimPrefix(m.MessageID, "<"); {
	case strings.HasPrefix(id, "review-"):
		return "review"
	case strings.HasPrefix(id, "digest-"):
		return "digest"
	case id != "":
		return ""
	}
	switch {
	case strings.HasPrefix(m.Subject, "Wochenrückblick "):
		return "review"
	case strings.HasPrefix(m.Subject, "Dein Überblick: "):
		return "digest"
	}
	return ""
}

// ReviewsGone are the older reviews and digests of each mailbox that go now: read, not flagged,
// not in the junk folder or trash already. The newest of each stays, read or not.
func ReviewsGone(cfg *config.Config, mails []store.Mail) []store.Mail {
	type key struct{ account, kind string }
	newest := map[key]store.Mail{}
	var own []store.Mail
	for _, m := range mails {
		kind := reviewKind(cfg, m)
		if kind == "" || config.InJunk(cfg, &m) {
			continue
		}
		if a, ok := cfg.Account(m.Account); ok && m.Folder == a.Trash {
			continue
		}
		own = append(own, m)
		k := key{m.Account, kind}
		if l, ok := newest[k]; !ok || m.Date.After(l.Date) || (m.Date.Equal(l.Date) && m.ID > l.ID) {
			newest[k] = m
		}
	}
	var gone []store.Mail
	for _, m := range own {
		if m.ID == newest[key{m.Account, reviewKind(cfg, m)}].ID || !m.Seen || m.Flagged {
			continue
		}
		gone = append(gone, m)
	}
	return gone
}

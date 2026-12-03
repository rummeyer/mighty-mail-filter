package config

import "time"

// DigestConfig: each morning one mail per mailbox — those getting the weekly review — with the
// automails come since the one before: newsletters, notifications, order steps, parcels, coupons
// and those about to run out. Off by default. Unless KeepUnread, the mails listed are marked read,
// so that they do not interrupt one by one.
type DigestConfig struct {
	On         bool `yaml:"on,omitempty"`
	Hour       *int `yaml:"hour,omitempty"` // default 7
	KeepUnread bool `yaml:"keep_unread,omitempty"`
}

// AtHour is the hour it is sent at.
func (d DigestConfig) AtHour() int {
	if d.Hour == nil || *d.Hour < 0 || *d.Hour > 23 {
		return 7
	}
	return *d.Hour
}

// Due is the last time it was due, at or before now: today at its hour, else yesterday's.
func (d DigestConfig) Due(now time.Time) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), d.AtHour(), 0, 0, 0, now.Location())
	if t.After(now) {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

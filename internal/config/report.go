package config

import (
	_ "embed"
	"time"
)

// The weekly review: each mailbox told by mail, in the page's look, what the filter did in its
// week — what came, what went to the junk folder and the trash, faked senders caught, who sent
// the most — and what waits to be looked at. Sent from an address of its own by SMTP, to each
// mailbox's own address, once a week at the day and hour set.

// ReportConfig is the weekly review: whether it is sent, from which address by which server,
// and when.
type ReportConfig struct {
	Enabled  bool   `yaml:"enabled,omitempty"`
	From     string `yaml:"from,omitempty"` // the address it comes from
	Host     string `yaml:"host,omitempty"` // its SMTP server
	Port     int    `yaml:"port,omitempty"` // 465 (TLS, the default) or 587 (STARTTLS)
	User     string `yaml:"user,omitempty"` // the login, if not the address
	Password string `yaml:"password,omitempty"`
	Weekday  *int   `yaml:"weekday,omitempty"` // 0 Sunday … 6 Saturday; Monday by default
	Hour     *int   `yaml:"hour,omitempty"`    // 0–23; 8 by default
	Link     string `yaml:"link,omitempty"`    // the page's address, for the button in the mail
	// KeepAll: the older reviews and digests stay; else each mailbox keeps the newest of each,
	// the older go to the trash once read.
	KeepAll bool `yaml:"keep_all,omitempty"`
}

func (r ReportConfig) SMTPPort() int {
	if r.Port == 0 {
		return 465
	}
	return r.Port
}

func (r ReportConfig) SMTPUser() string {
	if r.User != "" {
		return r.User
	}
	return r.From
}

func (r ReportConfig) Day() time.Weekday {
	if r.Weekday == nil || *r.Weekday < 0 || *r.Weekday > 6 {
		return time.Monday
	}
	return time.Weekday(*r.Weekday)
}

func (r ReportConfig) AtHour() int {
	if r.Hour == nil || *r.Hour < 0 || *r.Hour > 23 {
		return 8
	}
	return *r.Hour
}

// due is the last time the review was due at or before now: the day and hour set.
func (r ReportConfig) Due(now time.Time) time.Time {
	return weeklyDue(r.Day(), r.AtHour(), now)
}

package config

import (
	"path/filepath"
	"strings"
	"time"
)

// BackupConfig: every mailbox backed up on its own once a week, when switched on. Without Dir,
// each ZIP is kept on the machine in place of the one before, as a backup by hand; with Dir — a
// folder of a NAS mounted, say — they go there, named by their day, the newest Keep of each
// mailbox kept, none on the machine.
type BackupConfig struct {
	On            bool   `yaml:"on,omitempty"`             // off by default: a disk could fill up
	Weekday       *int   `yaml:"weekday,omitempty"`        // 0 Sunday … 6; default Sunday
	Hour          *int   `yaml:"hour,omitempty"`           // default 3
	NoAttachments bool   `yaml:"no_attachments,omitempty"` // with them by default: complete
	Dir           string `yaml:"dir,omitempty"`            // empty: beside the settings, one each
	Keep          int    `yaml:"keep,omitempty"`           // kept of each mailbox in Dir; default 3
}

// Day is the weekday the backups are made on.
func (b BackupConfig) Day() time.Weekday {
	if b.Weekday == nil || *b.Weekday < 0 || *b.Weekday > 6 {
		return time.Sunday
	}
	return time.Weekday(*b.Weekday)
}

// AtHour is the hour they are made at.
func (b BackupConfig) AtHour() int {
	if b.Hour == nil || *b.Hour < 0 || *b.Hour > 23 {
		return 3
	}
	return *b.Hour
}

// KeepCopies is how many backups of each mailbox are kept in Dir.
func (b BackupConfig) KeepCopies() int {
	if b.Keep < 1 {
		return 3
	}
	return b.Keep
}

// Folder is Dir, cleaned; empty without one.
func (b BackupConfig) Folder() string {
	if d := strings.TrimSpace(b.Dir); d != "" {
		return filepath.Clean(d)
	}
	return ""
}

// Due is the last time the backups were due, at or before now.
func (b BackupConfig) Due(now time.Time) time.Time {
	return weeklyDue(b.Day(), b.AtHour(), now)
}

// weeklyDue is the last time a weekly thing was due — its day, its hour — at or before now.
func weeklyDue(day time.Weekday, hour int, now time.Time) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	for t.Weekday() != day || t.After(now) {
		t = t.AddDate(0, 0, -1)
		t = time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, now.Location())
	}
	return t
}

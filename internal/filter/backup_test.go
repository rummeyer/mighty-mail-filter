package filter

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// The weekly backup into a folder: a ZIP per mailbox named by its day, the newest kept of each,
// listed for a restore; a name from outside the folder never taken.
func TestBackupAllIntoFolder(t *testing.T) {
	acc := imapServer(t, couponMail)
	dir, folder := t.TempDir(), t.TempDir()
	st, _ := store.OpenStore(dir)
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{acc}
		c.Backup = config.BackupConfig{On: true, Dir: folder, Keep: 2}
		return nil
	})
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	// Three older ones there already, and someone else's file.
	for i, day := range []string{"2026-11-01-0300", "2026-11-08-0300", "2026-11-15-0300"} {
		p := filepath.Join(folder, slug(acc.Name)+"-"+day+".zip")
		os.WriteFile(p, []byte("old"), 0o600)
		at := time.Date(2026, 11, 1+7*i, 3, 0, 0, 0, time.Local)
		os.Chtimes(p, at, at)
	}
	os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("x"), 0o600)
	if err := f.BackupAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	conf, _ := cfg.Read()
	kept, err := f.KeptBackups(conf)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].Account != acc.Name || kept[0].Size < 100 || kept[1].File != slug(acc.Name)+"-2026-11-15-0300.zip" {
		t.Fatalf("kept: %+v", kept)
	}
	if _, err := os.Stat(filepath.Join(folder, "notes.txt")); err != nil {
		t.Error("someone else's file removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "exports", slug(acc.Name)+".zip")); err == nil {
		t.Error("a copy on the machine too")
	}
	if _, err := f.KeptPath(conf, kept[0].File); err != nil {
		t.Errorf("a kept one: %v", err)
	}
	for _, bad := range []string{"../config.yaml", "/etc/passwd", "notes.txt", ""} {
		if _, err := f.KeptPath(conf, bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	// The NAS not mounted: said so, nothing made.
	cfg.Change(func(c *config.Config) error { c.Backup.Dir = filepath.Join(folder, "gone"); return nil })
	if err := f.BackupAll(context.Background()); err == nil {
		t.Error("a folder not there taken")
	}
}

// Without a folder, the backup is kept on the machine in place of the one before.
func TestBackupAllOnTheMachine(t *testing.T) {
	acc := imapServer(t, couponMail)
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Accounts, c.Backup.On = []config.Account{acc}, true; return nil })
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	if err := f.BackupAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := f.ExportFile(acc.Name); !ok {
		t.Error("no backup on the machine")
	}
}

// When the weekly backup is due: the day and hour set, Sunday 3:00 by default.
func TestBackupDue(t *testing.T) {
	var b config.BackupConfig
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local) // a Thursday
	if got := b.Due(now); !got.Equal(time.Date(2026, 11, 29, 3, 0, 0, 0, time.Local)) {
		t.Errorf("due: %v", got)
	}
	day, hour := 4, 9
	b = config.BackupConfig{Weekday: &day, Hour: &hour}
	if got := b.Due(now); !got.Equal(time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local)) {
		t.Errorf("Thursday 9:00: %v", got)
	}
}

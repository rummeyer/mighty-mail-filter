package filter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// The weekly backup, when switched on: every mailbox, one after the other, at the day and hour
// set — into the folder set, named by the day, the newest kept of each; without a folder, on the
// machine in place of the one before. Done once a week, failed or not, as the weekly review.

// backupState is when the backups were last made, beside the index.
type backupState struct {
	Done time.Time `json:"done"`
}

// Kept is a backup in the folder set: its file, the mailbox it is of, how big, made when.
type Kept struct {
	File    string    `json:"file"`
	Account string    `json:"account"`
	Size    int64     `json:"size"`
	Made    time.Time `json:"made"`
}

// keptName is a backup's name in the folder: the mailbox, its day and hour.
func keptName(account string, at time.Time) string {
	return fmt.Sprintf("%s-%s.zip", slug(account), at.Format("2006-01-02-1504"))
}

// KeptBackups are the backups in the folder set, the newest first; none without one.
func (f *Filter) KeptBackups(cfg *config.Config) ([]Kept, error) {
	dir := cfg.Backup.Folder()
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Kept
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		k := Kept{File: name, Size: info.Size(), Made: info.ModTime()}
		for _, a := range cfg.Accounts {
			if strings.HasPrefix(name, slug(a.Name)+"-") {
				k.Account = a.Name
			}
		}
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Made.After(out[j].Made) })
	return out, nil
}

// KeptPath is a backup's file in the folder set — by its name only, none outside it.
func (f *Filter) KeptPath(cfg *config.Config, file string) (string, error) {
	dir := cfg.Backup.Folder()
	if dir == "" || file == "" || file != filepath.Base(file) || !strings.HasSuffix(file, ".zip") {
		return "", errors.New("no such backup")
	}
	path := filepath.Join(dir, file)
	if _, err := os.Stat(path); err != nil {
		return "", errors.New("no such backup")
	}
	return path, nil
}

// BackupAll backs every mailbox up, one after the other, as the settings say; what failed.
func (f *Filter) BackupAll(ctx context.Context) error {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return err
	}
	attachments := !cfg.Backup.NoAttachments
	dir := cfg.Backup.Folder()
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("the backup folder %s is not there — the NAS not mounted?", dir)
		}
	}
	var errs []error
	for _, a := range cfg.Accounts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		st, err := f.claimExport(a.Name, attachments)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
			continue
		}
		if dir == "" {
			local, err := f.exportDir()
			if err != nil {
				return err
			}
			err = f.runExport(a, st, filepath.Join(local, slug(a.Name)+".zip"), "backed up on its own")
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
			}
			continue
		}
		if err := f.runExport(a, st, filepath.Join(dir, keptName(a.Name, time.Now())), "backed up to "+dir); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
			continue
		}
		f.pruneKept(cfg, a.Name)
	}
	return errors.Join(errs...)
}

// pruneKept removes a mailbox's backups in the folder but the newest ones to keep.
func (f *Filter) pruneKept(cfg *config.Config, account string) {
	kept, err := f.KeptBackups(cfg)
	if err != nil {
		return
	}
	n := 0
	for _, k := range kept {
		if k.Account != account {
			continue
		}
		if n++; n > cfg.Backup.KeepCopies() {
			if err := os.Remove(filepath.Join(cfg.Backup.Folder(), k.File)); err == nil {
				f.Log.Printf("%s: backup %s removed, %d newer kept", account, k.File, cfg.Backup.KeepCopies())
			}
		}
	}
}

// BackupLoop makes the weekly backups once due, looking every quarter of an hour, until ctx ends.
// Switched on, the first is made at the next time due, not at once.
func (f *Filter) BackupLoop(ctx context.Context) {
	path := filepath.Join(f.Cfg.Dir(), "mighty-mail-filter-backup.json")
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		if cfg, err := f.Cfg.Read(); err == nil && cfg.Backup.On {
			var st backupState
			store.ReadJSON(path, &st)
			now := time.Now()
			if due := cfg.Backup.Due(now); st.Done.Before(due) {
				if st.Done.IsZero() {
					st.Done = now
				} else {
					if err := f.BackupAll(ctx); err != nil {
						f.Log.Printf("weekly backup: %v", err)
					}
					st.Done = time.Now()
				}
				store.WriteJSON(path, st)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

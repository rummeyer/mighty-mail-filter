package filter

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
)

// Backing up a mailbox: every mail of every folder — not the trash, not the junk folder — with its
// attachments or without, as .eml files in a ZIP, and in it ManifestName: the folders, empty ones
// too, and of each mail its flags, the date the server received it and its Message-ID — all a
// restore needs. Kept on the machine to be downloaded from the page and removed there. It can
// take a while, so it runs on its own, its progress kept for the page.

// ManifestName is the backup's list of folders and mails, in the ZIP beside them.
const ManifestName = "mighty-mail-filter-backup.json"

// Manifest is what a backup holds besides the mails' sources.
type Manifest struct {
	Version     int            `json:"version"`
	Account     string         `json:"account"`
	Created     time.Time      `json:"created"`
	Attachments bool           `json:"attachments"`
	Folders     []string       `json:"folders"`
	Mails       []ManifestMail `json:"mails"`
}

// ManifestMail is a mail of a backup: its file in the ZIP, where it was, and how.
type ManifestMail struct {
	File      string    `json:"file"`
	Folder    string    `json:"folder"`
	Flags     []string  `json:"flags,omitempty"`
	Received  time.Time `json:"received,omitzero"`
	MessageID string    `json:"messageId,omitempty"`
}

// ExportState is how an export of a mailbox goes: mails done of all, and how it ended — the
// ZIP's file and size once there.
type ExportState struct {
	Running     bool      `json:"running"`
	Attachments bool      `json:"attachments"`
	Done        int       `json:"done"`
	Total       int       `json:"total"`
	Size        int64     `json:"size,omitempty"`
	File        string    `json:"file,omitempty"` // the name it is downloaded as
	Error       string    `json:"error,omitempty"`
	Started     time.Time `json:"started,omitzero"`
	Finished    time.Time `json:"finished,omitzero"`
}

// exportDir is where the ZIPs are kept until downloaded and removed: beside the settings, for
// this program's user only.
func (f *Filter) exportDir() (string, error) {
	dir := filepath.Join(f.Cfg.Dir(), "exports")
	return dir, os.MkdirAll(dir, 0o700)
}

// ExportFile is a mailbox's ZIP on disk, and the name it is downloaded as; ok false without one.
func (f *Filter) ExportFile(name string) (path, file string, ok bool) {
	dir, err := f.exportDir()
	if err != nil {
		return "", "", false
	}
	path = filepath.Join(dir, slug(name)+".zip")
	info, err := os.Stat(path)
	if err != nil {
		return "", "", false
	}
	return path, fmt.Sprintf("%s-%s.zip", slug(name), info.ModTime().Format("2006-01-02")), true
}

// ExportStatus is how the export of a mailbox goes; ended, its ZIP — also one from before a
// restart, kept on disk.
func (f *Filter) ExportStatus(name string) (ExportState, bool) {
	f.exportMu.Lock()
	st, ok := f.exportBy[name]
	var out ExportState
	if ok {
		out = *st
	}
	f.exportMu.Unlock()
	if out.Running {
		return out, true
	}
	path, file, there := f.ExportFile(name)
	if !there {
		out.File, out.Size = "", 0
		return out, ok
	}
	info, err := os.Stat(path)
	if err != nil {
		return out, ok
	}
	out.File, out.Size = file, info.Size()
	if out.Finished.IsZero() {
		out.Finished = info.ModTime()
	}
	return out, true
}

// RemoveExport removes a mailbox's ZIP, and what was known of its export.
func (f *Filter) RemoveExport(name string) error {
	f.exportMu.Lock()
	defer f.exportMu.Unlock()
	if st := f.exportBy[name]; st != nil && st.Running {
		return errors.New("the export of this mailbox is under way")
	}
	delete(f.exportBy, name)
	if path, _, ok := f.ExportFile(name); ok {
		return os.Remove(path)
	}
	return nil
}

// StartExport begins backing up a mailbox, in the background — with its attachments or without:
// one at a time per mailbox; a new one replaces the ZIP of before once done.
func (f *Filter) StartExport(name string, attachments bool) error {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return err
	}
	a, ok := cfg.Account(name)
	if !ok {
		return fmt.Errorf("no mailbox %q", name)
	}
	dir, err := f.exportDir()
	if err != nil {
		return err
	}
	st, err := f.claimExport(name, attachments)
	if err != nil {
		return err
	}
	go f.runExport(a, st, filepath.Join(dir, slug(a.Name)+".zip"), "ready to download")
	return nil
}

// claimExport notes an export of a mailbox begun — one at a time per mailbox.
func (f *Filter) claimExport(name string, attachments bool) (*ExportState, error) {
	f.exportMu.Lock()
	defer f.exportMu.Unlock()
	if st := f.exportBy[name]; st != nil && st.Running {
		return nil, errors.New("an export of this mailbox is under way")
	}
	if f.exportBy == nil {
		f.exportBy = map[string]*ExportState{}
	}
	st := &ExportState{Running: true, Attachments: attachments, Started: time.Now()}
	f.exportBy[name] = st
	return st, nil
}

// runExport backs a mailbox up into the ZIP final, and notes how it ended.
func (f *Filter) runExport(a config.Account, st *ExportState, final, done string) error {
	err := f.export(a, st, final)
	f.exportMu.Lock()
	st.Running, st.Finished = false, time.Now()
	if err != nil {
		st.Error = err.Error()
	}
	f.exportMu.Unlock()
	if err != nil {
		f.Log.Printf("%s: backup failed: %v", a.Name, err)
	} else {
		f.Log.Printf("%s: backup of %d mail(s) %s", a.Name, st.Done, done)
	}
	return err
}

// export reads the mailbox into the ZIP final, written beside it first and put in its place once
// whole — the one of before replaced.
func (f *Filter) export(a config.Account, st *ExportState, final string) error {
	part := final + ".part"
	defer os.Remove(part)
	file, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	z := zip.NewWriter(file)
	names := map[string]bool{}
	manifest := Manifest{Version: 1, Account: a.Name, Created: time.Now(), Attachments: st.Attachments}
	err = mailbox.ExportAll(a, st.Attachments, func(folders []string, n int) {
		manifest.Folders = folders
		f.exportMu.Lock()
		st.Total = n
		f.exportMu.Unlock()
	}, func(m mailbox.Exported) error {
		name := entryName(m, names)
		manifest.Mails = append(manifest.Mails, ManifestMail{File: name, Folder: m.Folder, Flags: m.Flags, Received: m.Received, MessageID: m.MessageID})
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if !m.Date.IsZero() {
			h.Modified = m.Date
		}
		w, err := z.CreateHeader(h)
		if err == nil {
			_, err = w.Write(m.Raw)
		}
		if err != nil {
			return err
		}
		f.exportMu.Lock()
		st.Done++
		f.exportMu.Unlock()
		return nil
	})
	if err == nil {
		var w io.Writer
		if w, err = z.CreateHeader(&zip.FileHeader{Name: ManifestName, Method: zip.Deflate, Modified: manifest.Created}); err == nil {
			enc := json.NewEncoder(w)
			enc.SetIndent("", " ")
			err = enc.Encode(manifest)
		}
	}
	if cerr := z.Close(); err == nil {
		err = cerr
	}
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if st.Done == 0 {
		return errors.New("no mail to export")
	}
	return os.Rename(part, final)
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} ._-]+`)

// slug is a name fit for a file: letters, digits, a few signs; spaces as hyphens.
func slug(s string) string {
	s = strings.TrimSpace(unsafeName.ReplaceAllString(s, ""))
	s = strings.Join(strings.Fields(s), "-")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s == "" {
		return "mail"
	}
	return s
}

// entryName is where a mail goes in the ZIP: its folder, then date, subject and UID — a name
// once only.
func entryName(m mailbox.Exported, taken map[string]bool) string {
	day := "undatiert"
	if !m.Date.IsZero() {
		day = m.Date.Format("2006-01-02")
	}
	folder := strings.Trim(strings.ReplaceAll(m.Folder, "\\", "/"), "/")
	name := fmt.Sprintf("%s/%s %s %d.eml", folder, day, slug(m.Subject), m.UID)
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s/%s %s %d-%d.eml", folder, day, slug(m.Subject), m.UID, i)
	}
	taken[name] = true
	return name
}

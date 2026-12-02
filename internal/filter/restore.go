package filter

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
)

// Restoring a backup into a mailbox — the one it was made of, or another: its folders made where
// missing, its mails put back with their flags and the date they were received; those there
// already, by Message-ID in the same folder, left out. A ZIP of before, without the manifest —
// an export of 1.5 — goes too: each .eml into the folder it is in, its date its file's.

// RestoreState is how a restore goes: mails done of all, put back, there already.
type RestoreState struct {
	Running  bool      `json:"running"`
	Done     int       `json:"done"`
	Total    int       `json:"total"`
	Added    int       `json:"added"`
	Skipped  int       `json:"skipped"`
	From     string    `json:"from"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
}

// RestoreStatus is how the restore into a mailbox goes, if there was one since the start.
func (f *Filter) RestoreStatus(target string) (RestoreState, bool) {
	f.exportMu.Lock()
	defer f.exportMu.Unlock()
	st, ok := f.restoreBy[target]
	if !ok {
		return RestoreState{}, false
	}
	return *st, true
}

// StartRestore puts the ZIP at zipPath back into the mailbox target, in the background — one at a
// time per mailbox. from is what the page says it came from; remove, the ZIP is removed after —
// one uploaded.
func (f *Filter) StartRestore(target, zipPath, from string, remove bool) error {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return err
	}
	a, ok := cfg.Account(target)
	if !ok {
		return fmt.Errorf("no mailbox %q", target)
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("not a ZIP to restore: %w", err)
	}
	mails, folders, err := restoreList(&r.Reader)
	r.Close()
	if err != nil {
		return err
	}
	if len(mails) == 0 {
		return errors.New("no mail in this ZIP")
	}
	f.exportMu.Lock()
	if st := f.restoreBy[target]; st != nil && st.Running {
		f.exportMu.Unlock()
		return errors.New("a restore into this mailbox is under way")
	}
	if f.restoreBy == nil {
		f.restoreBy = map[string]*RestoreState{}
	}
	st := &RestoreState{Running: true, Total: len(mails), From: from, Started: time.Now()}
	f.restoreBy[target] = st
	f.exportMu.Unlock()
	go func() {
		if remove {
			defer os.Remove(zipPath)
		}
		err := f.restore(a, zipPath, mails, folders, st)
		f.exportMu.Lock()
		st.Running, st.Finished = false, time.Now()
		if err != nil {
			st.Error = err.Error()
		}
		f.exportMu.Unlock()
		if err != nil {
			f.Log.Printf("%s: restore from %s failed after %d mail(s): %v", a.Name, from, st.Added, err)
		} else {
			f.Log.Printf("%s: restored from %s: %d mail(s) put back, %d there already", a.Name, from, st.Added, st.Skipped)
		}
	}()
	return nil
}

// restoreList is what a ZIP holds to restore: by its manifest, else every .eml in its folder.
func restoreList(z *zip.Reader) ([]ManifestMail, []string, error) {
	for _, e := range z.File {
		if e.Name != ManifestName {
			continue
		}
		rc, err := e.Open()
		if err != nil {
			return nil, nil, err
		}
		defer rc.Close()
		var m Manifest
		if err := json.NewDecoder(rc).Decode(&m); err != nil {
			return nil, nil, fmt.Errorf("the backup's list is broken: %w", err)
		}
		return m.Mails, m.Folders, nil
	}
	var mails []ManifestMail
	var folders []string
	seen := map[string]bool{}
	for _, e := range z.File {
		if !strings.HasSuffix(strings.ToLower(e.Name), ".eml") {
			continue
		}
		folder := path.Dir(e.Name)
		if folder == "." {
			folder = "INBOX"
		}
		if !seen[folder] {
			seen[folder] = true
			folders = append(folders, folder)
		}
		mails = append(mails, ManifestMail{File: e.Name, Folder: folder, Received: e.Modified})
	}
	return mails, folders, nil
}

// restore puts the mails back, one login for all.
func (f *Filter) restore(a config.Account, zipPath string, mails []ManifestMail, folders []string, st *RestoreState) error {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer z.Close()
	files := map[string]*zip.File{}
	for _, e := range z.File {
		files[e.Name] = e
	}
	r, err := mailbox.NewRestorer(a)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, folder := range folders {
		if err := r.Folder(folder); err != nil {
			return fmt.Errorf("folder %s: %w", folder, err)
		}
	}
	for _, m := range mails {
		e, ok := files[m.File]
		if !ok {
			return fmt.Errorf("%s is not in the ZIP", m.File)
		}
		rc, err := e.Open()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		id := m.MessageID
		if id == "" {
			// A ZIP of before: the Message-ID from the mail itself.
			if msg, err := mail.ReadMessage(bytes.NewReader(raw)); err == nil {
				id = strings.TrimSpace(msg.Header.Get("Message-ID"))
			}
		}
		received := m.Received
		if received.IsZero() {
			received = time.Now()
		}
		added, err := r.Put(mailbox.RestoreMail{Folder: m.Folder, Flags: m.Flags, Received: received, MessageID: id, Raw: raw})
		if err != nil {
			return fmt.Errorf("%s: %w", m.File, err)
		}
		f.exportMu.Lock()
		st.Done++
		if added {
			st.Added++
		} else {
			st.Skipped++
		}
		f.exportMu.Unlock()
	}
	return nil
}

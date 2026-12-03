package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mighty-mail-filter/internal/config"
)

// A ZIP exported, kept on the machine: offered, downloaded as a file, removed by its ×.
func TestExportDownloadAndRemove(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	s.cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{{Name: "Acme Privat"}}; return nil })
	if w := do(h, "GET", "/api/backup/file?account=Acme+Privat", "", "192.168.1.20:1", cookie); w.Code != http.StatusNotFound {
		t.Errorf("no export yet: %d", w.Code)
	}
	dir := filepath.Join(s.cfg.Dir(), "exports")
	os.MkdirAll(dir, 0o700)
	if err := os.WriteFile(filepath.Join(dir, "Acme-Privat.zip"), []byte("PK\x03\x04 a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := do(h, "GET", "/api/backup?account=Acme+Privat", "", "192.168.1.20:1", cookie)
	if !strings.Contains(w.Body.String(), `"file":"Acme-Privat-`) || !strings.Contains(w.Body.String(), `"size":10`) {
		t.Errorf("offered: %s", w.Body)
	}
	w = do(h, "GET", "/api/backup/file?account=Acme+Privat", "", "192.168.1.20:1", cookie)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment; filename=Acme-Privat-") || w.Body.String() != "PK\x03\x04 a zip" {
		t.Errorf("download: %d %v %q", w.Code, w.Header(), w.Body)
	}
	if w := do(h, "GET", "/api/backup/file?account=Acme+Privat", "", "192.168.1.20:1"); w.Code != http.StatusUnauthorized {
		t.Errorf("without a login: %d", w.Code)
	}
	if w := do(h, "DELETE", "/api/backup?account=Acme+Privat", "", "192.168.1.20:1", cookie); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "Acme-Privat.zip")); !os.IsNotExist(err) {
		t.Error("the ZIP still there")
	}
	if w := do(h, "GET", "/api/backup?account=Acme+Privat", "", "192.168.1.20:1", cookie); strings.Contains(w.Body.String(), `"file"`) {
		t.Errorf("still offered: %s", w.Body)
	}
}

// Restoring: from a backup kept, or a ZIP uploaded — anything else refused.
func TestRestoreRefused(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	s.cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{{Name: "Acme", Host: "imap.example.com", User: "me@example.com", Password: "x"}}
		return nil
	})
	if w := do(h, "POST", "/api/restore", `{"target":"Acme","from":"Acme"}`, "192.168.1.20:1", cookie); w.Code != http.StatusBadRequest {
		t.Errorf("no backup kept: %d", w.Code)
	}
	if w := do(h, "POST", "/api/restore/upload?target=Acme&name=x.zip", "not a zip", "192.168.1.20:1", cookie); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "ZIP") {
		t.Errorf("not a ZIP: %d %s", w.Code, w.Body)
	}
	if left, _ := filepath.Glob(filepath.Join(s.cfg.Dir(), "exports", "upload-*")); len(left) != 0 {
		t.Errorf("the upload left: %v", left)
	}
}

// The parcels' list says whether it all goes on its own: tidying and old automails both on.
func TestShipmentsAuto(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	for _, c := range []struct {
		keepAll, deleteOld bool
		want               string
	}{{false, true, `"auto":true`}, {false, false, `"auto":false`}, {true, true, `"auto":false`}} {
		s.cfg.Change(func(cfg *config.Config) error {
			cfg.Parcels.KeepAll, cfg.Bulk.DeleteOld = c.keepAll, c.deleteOld
			return nil
		})
		if w := do(h, "GET", "/api/shipments", "", "192.168.1.20:1", cookie); !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("keep all %v, delete old %v: %s", c.keepAll, c.deleteOld, w.Body)
		}
	}
}

// The weekly backup's settings: kept as given; a folder that is not there, or not a whole path,
// refused — the NAS not mounted.
func TestBackupSettings(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	folder := t.TempDir()
	body := `{"backup":{"on":true,"weekday":0,"hour":3,"attachments":true,"dir":"` + folder + `","keep":3}}`
	if w := do(h, "PUT", "/api/settings", body, "192.168.1.20:1", cookie); w.Code != 200 {
		t.Fatalf("saved: %d %s", w.Code, w.Body)
	}
	cfg, _ := s.cfg.Read()
	if !cfg.Backup.On || cfg.Backup.Folder() != folder || cfg.Backup.KeepCopies() != 3 || cfg.Backup.NoAttachments {
		t.Errorf("kept: %+v", cfg.Backup)
	}
	for _, dir := range []string{folder + "/gone", "relative/path"} {
		body := `{"backup":{"on":true,"weekday":0,"hour":3,"attachments":true,"dir":"` + dir + `","keep":3}}`
		if w := do(h, "PUT", "/api/settings", body, "192.168.1.20:1", cookie); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", dir, w.Code)
		}
	}
	if w := do(h, "GET", "/api/backup/kept", "", "192.168.1.20:1", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"kept":[]`) {
		t.Errorf("kept: %d %s", w.Code, w.Body)
	}
}

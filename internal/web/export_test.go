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
	if w := do(h, "GET", "/api/accounts/export/file?account=Acme+Privat", "", "192.168.1.20:1", cookie); w.Code != http.StatusNotFound {
		t.Errorf("no export yet: %d", w.Code)
	}
	dir := filepath.Join(s.cfg.Dir(), "exports")
	os.MkdirAll(dir, 0o700)
	if err := os.WriteFile(filepath.Join(dir, "Acme-Privat.zip"), []byte("PK\x03\x04 a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := do(h, "GET", "/api/accounts/export?account=Acme+Privat", "", "192.168.1.20:1", cookie)
	if !strings.Contains(w.Body.String(), `"file":"Acme-Privat-`) || !strings.Contains(w.Body.String(), `"size":10`) {
		t.Errorf("offered: %s", w.Body)
	}
	w = do(h, "GET", "/api/accounts/export/file?account=Acme+Privat", "", "192.168.1.20:1", cookie)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment; filename=Acme-Privat-") || w.Body.String() != "PK\x03\x04 a zip" {
		t.Errorf("download: %d %v %q", w.Code, w.Header(), w.Body)
	}
	if w := do(h, "GET", "/api/accounts/export/file?account=Acme+Privat", "", "192.168.1.20:1"); w.Code != http.StatusUnauthorized {
		t.Errorf("without a login: %d", w.Code)
	}
	if w := do(h, "DELETE", "/api/accounts/export?account=Acme+Privat", "", "192.168.1.20:1", cookie); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "Acme-Privat.zip")); !os.IsNotExist(err) {
		t.Error("the ZIP still there")
	}
	if w := do(h, "GET", "/api/accounts/export?account=Acme+Privat", "", "192.168.1.20:1", cookie); strings.Contains(w.Body.String(), `"file"`) {
		t.Errorf("still offered: %s", w.Body)
	}
}

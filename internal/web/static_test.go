package web

import (
	"io/fs"
	"net/http"
	"strings"
	"testing"
)

// Every file of the page is served: one added to static/ but not to the routes was a 404 — the
// paperclip of Große Mails, shown as nothing (2.12.2026).
func TestEveryFileOfThePageIsServed(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	entries, err := fs.ReadDir(webFiles, "static")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasSuffix(name, ".html") { // the pages: at / and /login
			continue
		}
		if w := do(h, "GET", "/"+name, "", "127.0.0.1:1", cookie); w.Code != http.StatusOK {
			t.Errorf("/%s: %d", name, w.Code)
		}
	}
}

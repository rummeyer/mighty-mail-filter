package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func testServer(t *testing.T) *server {
	dir := t.TempDir()
	cfg := &configFile{path: dir + "/config.yaml"}
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &Filter{cfg: cfg, store: st, log: log.New(io.Discard, "", 0), wake: make(chan struct{}, 1)}
	return newServer(cfg, st, f, &ringLog{max: 10})
}

const testPassword = "a long enough secret"

// loggedIn sets the password and logs in from home, for the tests past the door.
func loggedIn(t *testing.T, s *server, h http.Handler) *http.Cookie {
	if err := setPassword(s.cfg, testPassword); err != nil {
		t.Fatal(err)
	}
	w := do(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`, "127.0.0.1:1")
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	return w.Result().Cookies()[0]
}

func do(h http.Handler, method, path, body, remote string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = remote
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHomeOnly(t *testing.T) {
	s := testServer(t)
	h := s.routes()
	cookie := loggedIn(t, s, h)
	if w := do(h, "GET", "/api/status", "", "192.168.1.20:5000", cookie); w.Code != 200 {
		t.Errorf("at home: %d", w.Code)
	}
	for _, path := range []string{"/api/status", "/login", "/", "/app.js"} {
		if w := do(h, "GET", path, "", "203.0.113.5:5000"); w.Code != 403 {
			t.Errorf("%s from outside: %d", path, w.Code)
		}
	}
	if w := do(h, "POST", "/api/login", `{"password":"x"}`, "203.0.113.5:5000"); w.Code != 403 {
		t.Errorf("from outside: %d", w.Code)
	}
	// Behind a proxy on the machine: who it forwards counts.
	r := httptest.NewRequest("GET", "/api/status", nil)
	r.RemoteAddr = "127.0.0.1:4000"
	r.Header.Set("X-Forwarded-For", "203.0.113.5")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("forwarded from outside: %d", w.Code)
	}
}

func TestPasswordLogin(t *testing.T) {
	s := testServer(t)
	h := s.routes()
	home := "10.0.1.2:1000"
	// No password set: at home, straight in.
	if w := do(h, "GET", "/api/status", "", home); w.Code != 200 {
		t.Errorf("without a password: %d", w.Code)
	}
	if err := setPassword(s.cfg, "short"); err == nil {
		t.Error("short password taken")
	}
	if w := do(h, "PUT", "/api/settings", `{"password":"short"}`, home); w.Code != 400 {
		t.Errorf("short password: %d", w.Code)
	}
	// Set on the page: whoever set it stays in, everyone else is asked.
	w := do(h, "PUT", "/api/settings", `{"password":"a long enough secret"}`, home)
	if w.Code != 200 || len(w.Result().Cookies()) == 0 {
		t.Fatalf("set password: %d %s", w.Code, w.Body)
	}
	if w := do(h, "GET", "/api/status", "", home, w.Result().Cookies()[0]); w.Code != 200 {
		t.Errorf("who set it: %d", w.Code)
	}
	if w := do(h, "GET", "/api/status", "", home); w.Code != 401 {
		t.Errorf("with a password, at home too: %d", w.Code)
	}
	for i := 0; i < 5; i++ {
		if w := do(h, "POST", "/api/login", `{"password":"wrong"}`, "192.168.5.9:1"); w.Code != 401 {
			t.Errorf("wrong password: %d", w.Code)
		}
	}
	if w := do(h, "POST", "/api/login", `{"password":"a long enough secret"}`, "192.168.5.9:1"); w.Code != 429 {
		t.Errorf("locked after five: %d", w.Code)
	}
	w = do(h, "POST", "/api/login", `{"password":"a long enough secret"}`, "192.168.5.10:1")
	if w.Code != 200 {
		t.Fatalf("login: %d", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie: %+v", cookie)
	}
	if w := do(h, "GET", "/api/status", "", "192.168.5.10:1", cookie); w.Code != 200 {
		t.Errorf("logged in: %d", w.Code)
	}
	if w := do(h, "PUT", "/api/settings", `{"password":"short"}`, "192.168.5.10:1", cookie); w.Code != 400 {
		t.Errorf("short password: %d", w.Code)
	}
	if w := do(h, "PUT", "/api/settings", `{"removePassword":true}`, "192.168.5.10:1", cookie); w.Code != 200 {
		t.Errorf("settings: %d", w.Code)
	}
	if cfg, _ := s.cfg.read(); cfg.Web.Password == "" {
		t.Error("the page removed the password")
	}
	// Even with a password, from outside there is no login at all.
	if w := do(h, "POST", "/api/login", `{"password":"a long enough secret"}`, "203.0.113.10:1"); w.Code != 403 {
		t.Errorf("login from outside: %d", w.Code)
	}
}

func TestSettingsKeepSecrets(t *testing.T) {
	s := testServer(t)
	h := s.routes()
	home := "127.0.0.1:1"
	c := loggedIn(t, s, h)
	body := `{"apiKey":"sk-ant-test","accounts":[{"name":"Acme","host":"imap.example","port":993,"user":"me","password":"pw1","folders":["INBOX"," News ","INBOX"]}]}`
	if w := do(h, "PUT", "/api/settings", body, home, c); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// Saved again without the secrets: they stay.
	body = `{"accounts":[{"name":"Acme Mail","was":"Acme","host":"imap.example","port":993,"user":"me","password":"","folders":["INBOX"]}]}`
	if w := do(h, "PUT", "/api/settings", body, home, c); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	cfg, _ := s.cfg.read()
	if cfg.Anthropic.APIKey != "sk-ant-test" || cfg.Accounts[0].Password != "pw1" || cfg.Accounts[0].Name != "Acme Mail" {
		t.Errorf("secrets lost: %+v", cfg)
	}
	w := do(h, "GET", "/api/settings", "", home, c)
	if strings.Contains(w.Body.String(), "pw1") || strings.Contains(w.Body.String(), "sk-ant") {
		t.Errorf("secrets sent to the page: %s", w.Body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := testServer(t).routes()
	w := do(h, "GET", "/login", "", "127.0.0.1:1")
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("CSP: %q", w.Header().Get("Content-Security-Policy"))
	}
}

// Parcels: all the mails of one that arrived count as arrived, a proof of posting never does.
func TestShipments(t *testing.T) {
	s := testServer(t)
	h := s.routes()
	now := time.Now()
	s.store.Add([]*Mail{
		{ID: "1", Account: "Acme", Folder: "INBOX", Date: now.Add(-3 * time.Hour), Classified: true, Shipment: "transit", ShipmentRef: "JJD0001"},
		{ID: "2", Account: "Acme", Folder: "INBOX", Date: now.Add(-2 * time.Hour), Classified: true, Shipment: "delivered", ShipmentRef: "jjd0001"},
		{ID: "3", Account: "Acme", Folder: "INBOX", Date: now.Add(-1 * time.Hour), Classified: true, Shipment: "transit", ShipmentRef: "JJD0002"},
		{ID: "4", Account: "Acme", Folder: "INBOX", Date: now, Classified: true, Shipment: "receipt", ShipmentRef: "JJD0001"},
		{ID: "5", Account: "Acme", Folder: "INBOX", Date: now, Classified: true, Category: "order"},
	})
	w := do(h, "GET", "/api/shipments", "", "127.0.0.1:1")
	var out struct {
		Mails []struct {
			ID      string `json:"id"`
			Arrived bool   `json:"arrived"`
		} `json:"mails"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, m := range out.Mails {
		got[m.ID] = m.Arrived
	}
	want := map[string]bool{"1": true, "2": true, "3": false, "4": false}
	if len(got) != len(want) {
		t.Fatalf("parcels: %v", got)
	}
	for id, arrived := range want {
		if got[id] != arrived {
			t.Errorf("%s arrived %v, want %v", id, got[id], arrived)
		}
	}
}

// A login outlasts a restart, and a new password ends the others.
func TestLoginKept(t *testing.T) {
	s := testServer(t)
	cookie := loggedIn(t, s, s.routes())
	again := newServer(s.cfg, s.store, s.filter, &ringLog{max: 10})
	if w := do(again.routes(), "GET", "/api/status", "", "127.0.0.1:1", cookie); w.Code != 200 {
		t.Errorf("after a restart: %d", w.Code)
	}
	data, _ := os.ReadFile(again.sessionsPath())
	if strings.Contains(string(data), cookie.Value) {
		t.Error("the token itself kept on disk")
	}
	h := again.routes()
	w := do(h, "PUT", "/api/settings", `{"password":"another long secret"}`, "127.0.0.1:2", cookie)
	if w.Code != 200 {
		t.Fatalf("new password: %d", w.Code)
	}
	if w := do(h, "GET", "/api/status", "", "127.0.0.1:1", cookie); w.Code != 401 {
		t.Errorf("old login after a new password: %d", w.Code)
	}
	if w := do(h, "GET", "/api/status", "", "127.0.0.1:2", w.Result().Cookies()[0]); w.Code != 200 {
		t.Errorf("who set it: %d", w.Code)
	}
}

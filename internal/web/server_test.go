package web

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

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
	"mighty-mail-filter/internal/store"
)

func testServer(t *testing.T) *server {
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: dir + "/config.yaml"}
	st, err := store.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &filter.Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0), Wakeup: make(chan struct{}, 1)}
	return NewServer(cfg, st, f, &ringLog{max: 10})
}

const testPassword = "a long enough secret"

// loggedIn sets the password and logs in from home, for the tests past the door.
func loggedIn(t *testing.T, s *server, h http.Handler) *http.Cookie {
	if err := config.SetPassword(s.cfg, testPassword); err != nil {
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
	h := s.Routes()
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
	h := s.Routes()
	home := "10.0.1.2:1000"
	// No users: at home, straight in.
	if w := do(h, "GET", "/api/status", "", home); w.Code != 200 {
		t.Errorf("without users: %d", w.Code)
	}
	if err := config.SetPassword(s.cfg, "short"); err == nil {
		t.Error("short password taken")
	}
	short := `{"users":[{"name":"Admin","admin":true,"password":"short"}]}`
	if w := do(h, "PUT", "/api/settings", short, home); w.Code != 400 {
		t.Errorf("short password: %d", w.Code)
	}
	if w := do(h, "PUT", "/api/settings", `{"users":[{"name":"Admin","password":"a long enough secret"}]}`, home); w.Code != 400 {
		t.Errorf("no admin: %d", w.Code)
	}
	// Set up on the page: whoever did it is in, as the admin; everyone else is asked.
	w := do(h, "PUT", "/api/settings", `{"users":[{"name":"Admin","admin":true,"password":"a long enough secret"}]}`, home)
	if w.Code != 200 || len(w.Result().Cookies()) == 0 {
		t.Fatalf("set up: %d %s", w.Code, w.Body)
	}
	if w := do(h, "GET", "/api/status", "", home, w.Result().Cookies()[0]); w.Code != 200 {
		t.Errorf("who set it up: %d", w.Code)
	}
	if w := do(h, "GET", "/api/status", "", home); w.Code != 401 {
		t.Errorf("with users, at home too: %d", w.Code)
	}
	for i := 0; i < 5; i++ {
		if w := do(h, "POST", "/api/login", `{"name":"Admin","password":"wrong"}`, "192.168.5.9:1"); w.Code != 401 {
			t.Errorf("wrong password: %d", w.Code)
		}
	}
	if w := do(h, "POST", "/api/login", `{"name":"Admin","password":"a long enough secret"}`, "192.168.5.9:1"); w.Code != 429 {
		t.Errorf("locked after five: %d", w.Code)
	}
	if w := do(h, "POST", "/api/login", `{"name":"Nobody","password":"a long enough secret"}`, "192.168.5.11:1"); w.Code != 401 {
		t.Errorf("unknown name: %d", w.Code)
	}
	w = do(h, "POST", "/api/login", `{"name":"Admin","password":"a long enough secret"}`, "192.168.5.10:1")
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
	// Settings saved without the users: they stay.
	if w := do(h, "PUT", "/api/settings", `{}`, "192.168.5.10:1", cookie); w.Code != 200 {
		t.Errorf("settings: %d", w.Code)
	}
	if cfg, _ := s.cfg.Read(); len(cfg.Users) != 1 {
		t.Error("the users went")
	}
	// Even with users, from outside there is no login at all.
	if w := do(h, "POST", "/api/login", `{"password":"a long enough secret"}`, "203.0.113.10:1"); w.Code != 403 {
		t.Errorf("login from outside: %d", w.Code)
	}
}

// The one page password of before is an admin's, and its logins hold.
func TestLegacyPassword(t *testing.T) {
	s := testServer(t)
	os.WriteFile(s.cfg.Path, []byte("web:\n  password: x\n"), 0o600)
	cfg, _ := s.cfg.Read()
	if len(cfg.Users) != 1 || cfg.Users[0].Name != config.LegacyAdmin || !cfg.Users[0].Admin || cfg.Users[0].Password != "x" || cfg.Web.Password != "" {
		t.Errorf("%+v %+v", cfg.Users, cfg.Web)
	}
	os.WriteFile(s.sessionsPath(), []byte(`{"abc":"2999-01-01T00:00:00Z"}`), 0o600)
	if got := readSessions(s.sessionsPath()); got["abc"].User != config.LegacyAdmin {
		t.Errorf("%+v", got)
	}
}

// One not an admin sees the Spam, Automails and Aufräumen tabs of their mailbox only.
func TestUserHeldToMailbox(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	home := "127.0.0.1:1"
	s.cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{{Name: "Erika", Host: "h", User: "erika@example.com"}, {Name: "Max", Host: "h", User: "max@example.com"}}
		return nil
	})
	s.store.Add([]*store.Mail{
		{ID: "e", Account: "Erika", Folder: "INBOX", FromAddr: "a@spam.example", Subject: "E", Classified: true, Spam: true},
		{ID: "m", Account: "Max", Folder: "INBOX", FromAddr: "b@spam.example", Subject: "M", Classified: true, Spam: true},
	})
	if w := do(h, "PUT", "/api/settings", `{"accounts":[{"name":"Erika","was":"Erika","host":"h","user":"erika@example.com"},{"name":"Max","was":"Max","host":"h","user":"max@example.com"}],"users":[{"name":"Admin","admin":true,"password":"`+testPassword+`"},{"name":"Erika","account":"Lost","password":"`+testPassword+`"}]}`, home); w.Code != 400 {
		t.Errorf("a mailbox that is not there: %d", w.Code)
	}
	w := do(h, "PUT", "/api/settings", `{"accounts":[{"name":"Erika","was":"Erika","host":"h","user":"erika@example.com"},{"name":"Max","was":"Max","host":"h","user":"max@example.com"}],"users":[{"name":"Admin","admin":true,"password":"`+testPassword+`"},{"name":"Erika","account":"Erika","password":"`+testPassword+`"}]}`, home)
	if w.Code != 200 {
		t.Fatalf("set up: %d %s", w.Code, w.Body)
	}
	w = do(h, "POST", "/api/login", `{"name":"Erika","password":"`+testPassword+`"}`, home)
	if w.Code != 200 {
		t.Fatalf("login: %d", w.Code)
	}
	erika := w.Result().Cookies()[0]
	w = do(h, "GET", "/api/spam?account=Max", "", home, erika)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"e"`) || strings.Contains(w.Body.String(), `"id":"m"`) {
		t.Errorf("spam: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/settings", "/api/log", "/api/report/preview"} {
		if w := do(h, "GET", path, "", home, erika); w.Code != 403 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := do(h, "POST", "/api/learned/rule", `{"text":"x.example","spam":true}`, home, erika); w.Code != 403 {
		t.Errorf("rule: %d", w.Code)
	}
	if w := do(h, "GET", "/api/mails/view?id=m", "", home, erika); w.Code == 200 {
		t.Errorf("another's mail opened: %d", w.Code)
	}
	if got := s.owned(httptest.NewRequest("GET", "/", nil), []string{"e", "m"}); len(got) != 0 {
		t.Errorf("without a login, with users: %v", got)
	}
	var ses struct {
		User struct {
			Name    string `json:"name"`
			Admin   bool   `json:"admin"`
			Account string `json:"account"`
		} `json:"user"`
		Names []string `json:"names"`
	}
	json.Unmarshal(do(h, "GET", "/api/session", "", home, erika).Body.Bytes(), &ses)
	if ses.User.Name != "Erika" || ses.User.Admin || ses.User.Account != "Erika" || len(ses.Names) != 0 { // no users listed: the email is typed
		t.Errorf("session: %+v", ses)
	}
	// The mailbox renamed: she goes along.
	admin := do(h, "POST", "/api/login", `{"name":"Admin","password":"`+testPassword+`"}`, home).Result().Cookies()[0]
	w = do(h, "PUT", "/api/settings", `{"accounts":[{"name":"Erika M.","was":"Erika","host":"h","user":"erika@example.com"},{"name":"Max","was":"Max","host":"h","user":"max@example.com"}]}`, home, admin)
	if w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	if cfg, _ := s.cfg.Read(); cfg.Users[1].Account != "Erika M." {
		t.Errorf("held to %q", cfg.Users[1].Account)
	}
}

func TestSettingsKeepSecrets(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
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
	cfg, _ := s.cfg.Read()
	if cfg.Anthropic.APIKey != "sk-ant-test" || cfg.Accounts[0].Password != "pw1" || cfg.Accounts[0].Name != "Acme Mail" {
		t.Errorf("secrets lost: %+v", cfg)
	}
	w := do(h, "GET", "/api/settings", "", home, c)
	if strings.Contains(w.Body.String(), "pw1") || strings.Contains(w.Body.String(), "sk-ant") {
		t.Errorf("secrets sent to the page: %s", w.Body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := testServer(t).Routes()
	w := do(h, "GET", "/login", "", "127.0.0.1:1")
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("CSP: %q", w.Header().Get("Content-Security-Policy"))
	}
}

// Parcels: all the mails of one that arrived count as arrived, a proof of posting never does.
func TestShipments(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	now := time.Now()
	s.store.Add([]*store.Mail{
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
	cookie := loggedIn(t, s, s.Routes())
	again := NewServer(s.cfg, s.store, s.filter, &ringLog{max: 10})
	if w := do(again.Routes(), "GET", "/api/status", "", "127.0.0.1:1", cookie); w.Code != 200 {
		t.Errorf("after a restart: %d", w.Code)
	}
	data, _ := os.ReadFile(again.sessionsPath())
	if strings.Contains(string(data), cookie.Value) {
		t.Error("the token itself kept on disk")
	}
	h := again.Routes()
	w := do(h, "PUT", "/api/settings", `{"users":[{"name":"Admin","was":"Admin","admin":true,"password":"another long secret"}]}`, "127.0.0.1:2", cookie)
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

// The log outlasts a restart, and Löschen empties it, on disk too.
func TestLogKept(t *testing.T) {
	path := t.TempDir() + "/mighty-mail-filter.log"
	l := OpenLog(path, 3)
	for _, line := range []string{"one", "two", "three", "four"} {
		l.Write([]byte(line + "\n"))
	}
	again := OpenLog(path, 3)
	if got := strings.Join(again.Lines(), ","); got != "two,three,four" {
		t.Errorf("after a restart: %s", got)
	}
	for i := 0; i < 10; i++ {
		again.Write([]byte("more\n"))
	}
	if data, _ := os.ReadFile(path); strings.Count(string(data), "\n") > 6 {
		t.Errorf("the file not cut back: %d lines", strings.Count(string(data), "\n"))
	}
	if err := again.Clear(); err != nil || len(again.Lines()) != 0 || len(OpenLog(path, 3).Lines()) != 0 {
		t.Errorf("cleared: %v %v", err, again.Lines())
	}
}

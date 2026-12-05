package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// No switch of their own: the review and the digest go as the mailboxes are ticked, once the
// sender is set; the page shows the ticks as what happens. The previews are of the mailbox of the
// one logged in.
func TestReviewsByTicks(t *testing.T) {
	s := testServer(t)
	s.filter.History, _ = store.OpenHistory(t.TempDir())
	h := s.Routes()
	home := "127.0.0.1:1"
	s.cfg.Change(func(c *config.Config) error {
		c.Accounts = []config.Account{{Name: "Erika", Host: "h", User: "erika@example.com"}, {Name: "Max", Host: "h", User: "max@example.com"}}
		c.Report = config.ReportConfig{From: "review@example.com", Host: "smtp.example.com", Password: "pw"}
		return nil
	})
	// Off before: shown unticked, though nothing was ever unticked.
	var out struct {
		Accounts []struct {
			Name   string `json:"name"`
			Review bool   `json:"review"`
			Digest bool   `json:"digest"`
		} `json:"accounts"`
	}
	w := do(h, "GET", "/api/settings", "", home)
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Accounts) != 2 || out.Accounts[0].Review || out.Accounts[0].Digest {
		t.Fatalf("shown: %s", w.Body)
	}
	save := func(erikaReview, erikaDigest bool) {
		body := `{"report":{"from":"review@example.com","host":"smtp.example.com","weekday":1,"hour":8},"digest":{"hour":7,"markRead":true},` +
			`"accounts":[{"name":"Erika","was":"Erika","host":"h","user":"erika@example.com","review":` + jsonBool(erikaReview) + `,"digest":` + jsonBool(erikaDigest) + `},` +
			`{"name":"Max","was":"Max","host":"h","user":"max@example.com","review":false,"digest":false}]}`
		if w := do(h, "PUT", "/api/settings", body, home); w.Code != 200 {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
	}
	save(true, false)
	cfg, _ := s.cfg.Read()
	if !cfg.Report.Enabled || cfg.Digest.On || !cfg.Accounts[0].Reviewed() || cfg.Accounts[1].Reviewed() || cfg.Accounts[0].Digested() {
		t.Errorf("review only: %+v %+v", cfg.Report.Enabled, cfg.Digest.On)
	}
	// Keeping all reviews survives the sender's fields being saved anew.
	if w := do(h, "PUT", "/api/settings", `{"reviewsTidy":false}`, home); w.Code != 200 {
		t.Fatalf("tidy: %d %s", w.Code, w.Body)
	}
	save(false, true)
	cfg, _ = s.cfg.Read()
	if !cfg.Report.KeepAll {
		t.Error("keep all lost on save")
	}
	if cfg.Report.Enabled || !cfg.Digest.On {
		t.Errorf("digest only: %v %v", cfg.Report.Enabled, cfg.Digest.On)
	}
	// Previews: the mailbox of the address logged in with — no pick.
	cookie := loggedInAs(t, s, h, "max@example.com")
	w = do(h, "GET", "/api/report/preview", "", home, cookie)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "max@example.com") {
		t.Errorf("review preview: %d", w.Code)
	}
	w = do(h, "GET", "/api/digest/preview", "", home, cookie)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Max") {
		t.Errorf("digest preview: %d", w.Code)
	}
	other := loggedInAs(t, s, h, "boss@example.com")
	if w := do(h, "GET", "/api/digest/preview", "", home, other); w.Code != 404 {
		t.Errorf("no mailbox of one's own: %d", w.Code)
	}
}

func jsonBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// loggedInAs adds an admin of that address and logs in as them.
func loggedInAs(t *testing.T, s *server, h interface {
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}, name string) *http.Cookie {
	t.Helper()
	if err := s.cfg.Change(func(c *config.Config) error {
		hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
		c.Users = append(c.Users, config.User{Name: name, Admin: true, Password: string(hash)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w := do(h, "POST", "/api/login", `{"name":"`+name+`","password":"`+testPassword+`"}`, "127.0.0.1:1")
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	return w.Result().Cookies()[0]
}

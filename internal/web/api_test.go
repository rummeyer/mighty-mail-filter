package web

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
	"mighty-mail-filter/internal/store"
)

// The lists the page shows: spam in the inbox, the junk folder, coupons, automails — each
// without the text's beginning, which a list never shows.
func TestListEndpoints(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	s.cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{{Name: "a"}}; return nil })
	old := time.Now().AddDate(0, -6, 0)
	s.store.Add([]*store.Mail{
		{ID: "spam", Account: "a", Folder: "INBOX", Classified: true, Spam: true, Snippet: "secret text", Date: old},
		{ID: "junk", Account: "a", Folder: "Spam", Classified: true, Spam: true},
		{ID: "coupon", Account: "a", Folder: "INBOX", Classified: true, Coupon: true, CouponExpires: "2020-01-01", Date: old},
		{ID: "news", Account: "a", Folder: "INBOX", Classified: true, Category: "newsletter", Date: old},
		{ID: "mail", Account: "a", Folder: "INBOX", Classified: true, Category: "personal"},
	})
	for path, want := range map[string]string{"/api/spam": "spam", "/api/junk": "junk", "/api/coupons": "coupon", "/api/bulk": "news"} {
		w := do(h, "GET", path, "", "127.0.0.1:1", cookie)
		var out struct {
			Mails []struct {
				ID      string `json:"id"`
				Snippet string `json:"snippet"`
				Tick    bool   `json:"tick"`
			} `json:"mails"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		if len(out.Mails) != 1 || out.Mails[0].ID != want || out.Mails[0].Snippet != "" {
			t.Errorf("%s: %s", path, w.Body)
		}
		if (path == "/api/coupons" || path == "/api/bulk") && !out.Mails[0].Tick {
			t.Errorf("%s: old one not ticked", path)
		}
	}
}

// Rules from the page: made, then forgotten — the marks they made with them.
func TestRuleEndpoints(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	s.store.Add([]*store.Mail{{ID: "1", FromAddr: "news@shop.example", Classified: true, Spam: true}})
	if w := do(h, "POST", "/api/learned/rule", `{"text":"shop.example","spam":false}`, "127.0.0.1:1", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"marked":1`) {
		t.Fatalf("rule: %d %s", w.Code, w.Body)
	}
	if m, _ := s.store.Get("1"); m.IsSpam() {
		t.Error("rule not applied")
	}
	if w := do(h, "POST", "/api/learned/forget", `{"sender":"@shop.example"}`, "127.0.0.1:1", cookie); w.Code != 200 {
		t.Fatalf("forget: %d %s", w.Code, w.Body)
	}
	if m, _ := s.store.Get("1"); !m.IsSpam() || m.Marked != "" {
		t.Errorf("forgotten, the mark stays: %+v", m)
	}
}

// Deleting from the page answers at once with an action number; the action runs on its own,
// its progress at /api/work, one at a time.
func TestDeleteAsWork(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	w := do(h, "POST", "/api/mails/delete", `{"ids":["nothing"],"keepLists":true}`, "127.0.0.1:1", cookie)
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"work":1`) {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	for s.filter.Work().Active {
		time.Sleep(5 * time.Millisecond)
	}
	var work filter.Work
	json.Unmarshal(do(h, "GET", "/api/work", "", "127.0.0.1:1", cookie).Body.Bytes(), &work)
	if work.ID != 1 || work.Active || work.Error != "" {
		t.Errorf("work: %+v", work)
	}
}

// fakeAPIAnswers answers the AI's requests in turn: the plan, then the explanation.
func fakeAPIAnswers(t *testing.T, answers ...string) *[]string {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, string(body))
		answer := answers[min(len(asked), len(answers))-1]
		mu.Unlock()
		var req map[string]any
		json.Unmarshal(body, &req)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": req["model"],
			"content":     []map[string]any{{"type": "text", "text": answer}},
			"stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	return &asked
}

const emptyPlan = `"about":"","rule_text":"","rule_as":"","folder_account":"","folder_name":"","folder_op":"","folder_target":"","action":"list","accounts":[],"folders":[],"since":"","before":"","from":"","subject":"","categories":[],"spam":"any","coupon":"any","criteria":"","summary":""`

// The chat's other kinds: a question about the filter answered from its data; a rule and a
// folder proposed, not made.
func TestQueryKinds(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Anthropic.APIKey = "test"; return nil })
	st, _ := store.OpenStore(dir)
	st.Add([]*store.Mail{{ID: "1", Account: "a", Folder: "Spam", FromAddr: "news@shop.example", Subject: "Sale", Classified: true, Spam: true, SpamWhy: "advertising"}})
	f := &filter.Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	ask := func(question string) []filter.QueryEvent {
		var events []filter.QueryEvent
		if err := f.Query(context.Background(), question, "", func(e filter.QueryEvent) { events = append(events, e) }); err != nil {
			t.Fatal(err)
		}
		return events
	}

	asked := fakeAPIAnswers(t, `{"kind":"explain",`+strings.Replace(emptyPlan, `"about":""`, `"about":"shop.example"`, 1)+`}`, `{"answer":"Weil die KI es für Werbung hält."}`)
	events := ask("Warum ist shop.example Spam?")
	if len(events) != 1 || events[0].Type != "answer" || !strings.Contains(events[0].Text, "Werbung") {
		t.Errorf("explain: %+v", events)
	}
	if len(*asked) != 2 || !strings.Contains((*asked)[1], "news@shop.example") || !strings.Contains((*asked)[1], "advertising") {
		t.Errorf("the explanation was not given the mail: %d requests", len(*asked))
	}

	fakeAPIAnswers(t, `{"kind":"rule",`+strings.Replace(strings.Replace(emptyPlan, `"rule_text":""`, `"rule_text":"shop.example"`, 1), `"rule_as":""`, `"rule_as":"ham"`, 1)+`}`)
	events = ask("shop.example immer erlauben")
	if len(events) != 1 || events[0].Proposal == nil || events[0].Proposal.Rule != "@shop.example" || events[0].Proposal.Count != 1 {
		t.Errorf("rule: %+v", events)
	}
	if v := st.Learned().Senders["@shop.example"]; v != "" {
		t.Error("the rule was made before it was confirmed")
	}

	fakeAPIAnswers(t, `{"kind":"folder",`+strings.Replace(strings.Replace(emptyPlan, `"folder_name":""`, `"folder_name":"Alt"`, 1), `"folder_op":""`, `"folder_op":"delete"`, 1)+`}`)
	events = ask("Ordner Alt löschen")
	if len(events) != 1 || events[0].Proposal == nil || events[0].Proposal.Problem != "not_found" {
		t.Errorf("folder with no mailbox: %+v", events)
	}
}

// One's own domains from the settings, and a mail signed by one marked wanted when relearned.
func TestOwnRelearned(t *testing.T) {
	st, _ := store.OpenStore(t.TempDir())
	st.Add([]*store.Mail{
		{ID: "signed", FromAddr: "me@home.example", Signed: []string{"home.example"}},
		{ID: "faked", FromAddr: "me@home.example"},
	})
	st.SetOwn((&config.Config{Accounts: []config.Account{{User: "me@home.example"}}}).OwnDomains())
	st.Relearn()
	if m, _ := st.Get("signed"); m.Marked != "ham" {
		t.Errorf("signed: %+v", m)
	}
	if m, _ := st.Get("faked"); m.Marked != "" {
		t.Errorf("faked: %+v", m)
	}
}

// Sorting: the mails not sorted yet shown to the AI, its verdict kept; a sender taught wins over
// it; what was sorted is not asked again.
func TestClassifyRound(t *testing.T) {
	asked := fakeAPIAnswers(t, `{"mails":[
		{"id":"1","spam":true,"spam_reason":"ads","category":"newsletter","coupon":false,"coupon_what":"","coupon_expires":"","shipment":"","shipment_ref":"","shipment_what":""},
		{"id":"2","spam":true,"spam_reason":"ads","category":"newsletter","coupon":false,"coupon_what":"","coupon_expires":"","shipment":"","shipment_ref":"","shipment_what":""}]}`)
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Anthropic.APIKey = "test"; return nil })
	st, _ := store.OpenStore(dir)
	st.Add([]*store.Mail{
		{ID: "a", FromAddr: "news@shop.example", Subject: "Sale", Date: time.Now()},
		{ID: "b", FromAddr: "friend@home.example", Subject: "Hi", Date: time.Now()},
		{ID: "done", FromAddr: "x@y.example", Classified: true, ShipChecked: true},
	})
	st.TeachAll([]store.Mail{{FromAddr: "friend@home.example"}}, false)
	f := &filter.Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	conf, _ := cfg.Read()
	if err := f.Classify(context.Background(), conf); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 1 || strings.Contains((*asked)[0], "x@y.example") {
		t.Errorf("asked %d time(s), the sorted mail again: %v", len(*asked), strings.Contains((*asked)[0], "x@y.example"))
	}
	if m, _ := st.Get("a"); !m.Classified || !m.IsSpam() || m.Category != "newsletter" {
		t.Errorf("a: %+v", m)
	}
	if m, _ := st.Get("b"); !m.Classified || m.IsSpam() {
		t.Errorf("b, a sender taught as not spam: %+v", m)
	}
}

// What the AI takes to be too important to delete is no automail; automails sorted before it
// was asked are asked again, once, the rest not.
func TestKeepByAI(t *testing.T) {
	c := &config.Config{}
	if m := (store.Mail{Category: "order", Subject: "Ihr Aufenthalt", Keep: "Buchung"}); c.IsBulk(&m) {
		t.Error("important one is an automail")
	}
	asked := fakeAPIAnswers(t, `{"mails":[
		{"id":"1","spam":false,"spam_reason":"","category":"order","coupon":false,"coupon_what":"","coupon_expires":"","shipment":"","shipment_ref":"","shipment_what":"","keep":"Buchung Haus am Meer"}]}`)
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Anthropic.APIKey = "test"; return nil })
	st, _ := store.OpenStore(dir)
	st.Add([]*store.Mail{
		{ID: "old", FromAddr: "info@stay.example", Subject: "Ihr Aufenthalt", Category: "order", Classified: true, ShipChecked: true},
		{ID: "personal", FromAddr: "friend@home.example", Category: "personal", Classified: true, ShipChecked: true},
	})
	f := &filter.Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0)}
	conf, _ := cfg.Read()
	if err := f.Classify(context.Background(), conf); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 1 || strings.Contains((*asked)[0], "friend@home.example") {
		t.Errorf("asked %d time(s), a personal mail too: %v", len(*asked), len(*asked) > 0 && strings.Contains((*asked)[0], "friend@home.example"))
	}
	if m, _ := st.Get("old"); m.Keep != "Buchung Haus am Meer" || !m.KeepChecked || conf.IsBulk(&m) {
		t.Errorf("old: %+v", m)
	}
	if m, _ := st.Get("personal"); !m.KeepChecked {
		t.Error("personal not taken as checked")
	}
}

// What is to be kept — by the AI's word or a keep-word — comes ticked in no list: not as an old
// parcel's mail, not as an old coupon.
func TestKeptNotTicked(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	s.cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{{Name: "a"}}; return nil })
	old := time.Now().AddDate(-1, 0, 0)
	s.store.Add([]*store.Mail{
		{ID: "invoice", Account: "a", Folder: "INBOX", Classified: true, Shipment: "announced", Subject: "Ihre Rechnung", Date: old},
		{ID: "important", Account: "a", Folder: "INBOX", Classified: true, Shipment: "delivered", Keep: "Rechnung", Date: old},
		{ID: "booked", Account: "a", Folder: "INBOX", Classified: true, Shipment: "delivered", Snippet: "Ihre Buchung", Date: old},
		{ID: "parcel", Account: "a", Folder: "INBOX", Classified: true, Shipment: "delivered", Date: old},
		{ID: "coupon", Account: "a", Folder: "INBOX", Classified: true, Coupon: true, Keep: "Gutschein-Code", Date: old},
	})
	ticked := map[string]bool{}
	for _, path := range []string{"/api/shipments", "/api/coupons"} {
		var out struct {
			Mails []struct {
				ID   string `json:"id"`
				Tick bool   `json:"tick"`
			} `json:"mails"`
		}
		json.Unmarshal(do(h, "GET", path, "", "127.0.0.1:1", cookie).Body.Bytes(), &out)
		for _, m := range out.Mails {
			ticked[m.ID] = m.Tick
		}
	}
	if ticked["invoice"] || ticked["important"] || ticked["booked"] || ticked["coupon"] || !ticked["parcel"] {
		t.Errorf("ticked: %v", ticked)
	}
}

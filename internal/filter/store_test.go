package filter

import (
	"errors"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// A rule asked for in the chat: proposed with what it fits, made, and forgotten with its marks.
func TestChatRule(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	st.Add([]*store.Mail{{ID: "1", FromAddr: "news@shop.example", Spam: true, Classified: true}, {ID: "2", FromAddr: "x@other.example"}})
	f := &Filter{Cfg: &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}, Store: st, Log: log.New(io.Discard, "", 0)}
	p := f.ruleProposal("shop.example", "ham")
	if p.Problem != "" || p.Rule != "@shop.example" || p.Count != 1 {
		t.Fatalf("proposal: %+v", p)
	}
	if n, _, err := f.DoProposal(p); err != nil || n != 1 {
		t.Fatalf("made: %d %v", n, err)
	}
	if m, _ := st.Get("1"); m.IsSpam() {
		t.Error("still spam")
	}
	if p := f.ruleProposal("nothing.example", "forget"); p.Problem != "no_rule" {
		t.Errorf("forget what is not: %+v", p)
	}
	if n, _, err := f.DoProposal(Proposal{Kind: "rule", Rule: "@shop.example", As: "forget"}); err != nil || n != 1 {
		t.Fatalf("forgotten: %d %v", n, err)
	}
	if m, _ := st.Get("1"); !m.IsSpam() {
		t.Error("the AI's verdict not back")
	}
	data := f.explainData(&config.Config{}, "shop.example", "")
	if !strings.Contains(data, "news@shop.example") || !strings.Contains(data, "spam") {
		t.Errorf("explain data: %s", data)
	}
}

// One's own domain is never a rule: refused when asked for, not learned from a tick or a move;
// the mail itself is marked all the same.
func TestOwnNeverTaught(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.OpenStore(dir)
	st.SetOwn([]string{"home.example"})
	for _, text := range []string{"home.example", "me@home.example", "@mail.home.example"} {
		if _, err := st.Rule(text, true); !errors.Is(err, store.ErrOwn) {
			t.Errorf("rule for %q: %v", text, err)
		}
	}
	if _, err := st.Rule("home.example.other", false); err != nil {
		t.Errorf("a domain only named alike: %v", err)
	}
	st.Add([]*store.Mail{{ID: "1", FromAddr: "scanner@home.example"}, {ID: "2", FromAddr: "news@shop.example"}})
	st.TeachAll([]store.Mail{{ID: "1", FromAddr: "scanner@home.example"}, {ID: "2", FromAddr: "news@shop.example"}}, true)
	l := st.Learned()
	if _, ok := l.Senders["scanner@home.example"]; ok {
		t.Error("own address learned")
	}
	if l.Senders["news@shop.example"] != "spam" {
		t.Error("other sender not learned")
	}
	if m, _ := st.Get("1"); m.Marked != "spam" {
		t.Errorf("the mail itself not marked: %+v", m)
	}
	f := &Filter{Cfg: &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}, Store: st, Log: log.New(io.Discard, "", 0)}
	if p := f.ruleProposal("home.example", "spam"); p.Problem != "own_domain" {
		t.Errorf("chat: %+v", p)
	}
}

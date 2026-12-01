package filter

import (
	"context"
	"errors"
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"

	"mighty-mail-filter/internal/ai"
	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

func TestPlanAdmits(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	m := &store.Mail{Account: "Acme", Folder: "INBOX", From: "Amazon.de", FromAddr: "auto@amazon.de", Subject: "Ihre Rechnung", Date: time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local), Classified: true, Category: "order"}
	cases := []struct {
		name string
		plan ai.Plan
		want bool
	}{
		{"all", ai.Plan{}, true},
		{"account", ai.Plan{Accounts: []string{"acme"}}, true},
		{"other account", ai.Plan{Accounts: []string{"Private"}}, false},
		{"since", ai.Plan{Since: "2026-01-01"}, true},
		{"before", ai.Plan{Before: "2026-03-01"}, false},
		{"from", ai.Plan{From: "amazon"}, true},
		{"subject", ai.Plan{Subject: "gutschein"}, false},
		{"category", ai.Plan{Categories: []string{"order", "finance"}}, true},
		{"spam", ai.Plan{Spam: "yes"}, false},
		{"coupon", ai.Plan{Coupon: "expired"}, false},
	}
	for _, c := range cases {
		if got := c.plan.Admits(m, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestBeyondRead(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -90)
	if got := beyondRead(ai.Plan{Before: "2020-01-01"}, time.Time{}); got != "" {
		t.Errorf("all read: %q", got)
	}
	if got := beyondRead(ai.Plan{Before: "2026-08-27"}, since); got != "2026-08-29" {
		t.Errorf("older than 3 months, 90 days read: %q", got)
	}
	if got := beyondRead(ai.Plan{Before: "2026-11-01"}, since); got != "" {
		t.Errorf("within: %q", got)
	}
	if got := beyondRead(ai.Plan{Since: "2026-01-01"}, since); got != "2026-08-29" {
		t.Errorf("since before: %q", got)
	}
}

// Ticked: parcels clearable or old, never a proof of posting; coupons expired, or old without a
// date, never one still valid.
func TestTicks(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		got, want bool
	}{
		{"transit new", TickParcel(store.Mail{Shipment: "transit"}, false, false), false},
		{"delivered new", TickParcel(store.Mail{Shipment: "delivered"}, true, false), false},
		{"delivered old", TickParcel(store.Mail{Shipment: "delivered"}, true, true), true},
		{"receipt old", TickParcel(store.Mail{Shipment: "receipt"}, false, true), false},
		{"problem open, new", TickParcel(store.Mail{Shipment: "problem"}, false, false), false},
		{"problem open, old", TickParcel(store.Mail{Shipment: "problem"}, false, true), true},
		{"problem arrived, new", TickParcel(store.Mail{Shipment: "problem"}, true, false), false},
		{"coupon expired", TickCoupon(store.Mail{Coupon: true, CouponExpires: "2026-09-30"}, false, now), true},
		{"coupon undated, new", TickCoupon(store.Mail{Coupon: true}, false, now), false},
		{"coupon undated, old", TickCoupon(store.Mail{Coupon: true}, true, now), true},
		{"gift card valid, old", TickCoupon(store.Mail{Coupon: true, CouponExpires: "2027-12-31"}, true, now), false},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %v, want %v", c.name, c.got, c.want)
		}
	}
}

// Automails: newsletters, advertising, notifications, order steps — not coupons, parcels, spam or invoices.
func TestIsBulk(t *testing.T) {
	for _, c := range []struct {
		m    store.Mail
		want bool
	}{
		{store.Mail{Category: "newsletter"}, true},
		{store.Mail{Category: "shopping"}, true},
		{store.Mail{Category: "social"}, true},
		{store.Mail{Category: "newsletter", Coupon: true}, false},
		{store.Mail{Category: "shopping", Shipment: "transit"}, false},
		{store.Mail{Category: "newsletter", Spam: true}, false},
		{store.Mail{Category: "newsletter", Spam: true, Marked: "ham"}, true},
		{store.Mail{Category: "finance"}, false},
		{store.Mail{Category: "notification", Subject: "Neue Nachricht von einem Mitglied"}, true},
		{store.Mail{Category: "order", Subject: "Bestellt: Levi's 511"}, true},
		{store.Mail{Category: "order", Subject: "Rechnung zu deiner Bestellung"}, false},
		{store.Mail{Category: "order", Subject: "Your receipt from Playdate"}, false},
		{store.Mail{Category: "notification", Subject: "Neues Dokument \"Auskunft\""}, false},
		{store.Mail{Category: "personal"}, false},
		{store.Mail{Listed: true}, true},                        // not sorted, by a list: a newsletter
		{store.Mail{Listed: true, Category: "personal"}, false}, // the AI's word first
		{store.Mail{}, false},
	} {
		if got := (&config.Config{}).IsBulk(&c.m); got != c.want {
			t.Errorf("%+v: %v", c.m, got)
		}
	}
}

// The kinds and the words to keep, as set.
func TestBulkSettings(t *testing.T) {
	c := &config.Config{Bulk: config.BulkConfig{Kinds: []string{"newsletter"}, Keep: []string{"Wichtig"}}}
	for _, x := range []struct {
		m    store.Mail
		want bool
	}{
		{store.Mail{Category: "newsletter", Subject: "Neu im Shop"}, true},
		{store.Mail{Category: "order", Subject: "Bestellt"}, false},
		{store.Mail{Category: "newsletter", Subject: "WICHTIG: neue AGB"}, false},
		{store.Mail{Category: "newsletter", Subject: "Ihre Rechnung"}, true},
	} {
		if got := c.IsBulk(&x.m); got != x.want {
			t.Errorf("%+v: %v", x.m, got)
		}
	}
}

// A long action runs on its own, one at a time, and tells how far it got.
func TestWork(t *testing.T) {
	f := &Filter{}
	release := make(chan struct{})
	id, err := f.Start("Moving", 10, func(step func(int)) (any, error) {
		step(4)
		<-release
		step(6)
		return "done", nil
	})
	if err != nil || id != 1 {
		t.Fatalf("start: %d %v", id, err)
	}
	if _, err := f.Start("Another", 1, func(func(int)) (any, error) { return nil, nil }); err != ErrBusy {
		t.Errorf("second while busy: %v", err)
	}
	for f.Work().Done < 4 {
		time.Sleep(time.Millisecond)
	}
	if w := f.Work(); !w.Active || w.Done != 4 || w.Total != 10 || w.Label != "Moving" {
		t.Errorf("under way: %+v", w)
	}
	close(release)
	for f.Work().Active {
		time.Sleep(time.Millisecond)
	}
	if w := f.Work(); w.Done != 10 || w.Result != "done" || w.Error != "" {
		t.Errorf("done: %+v", w)
	}
}

// Taken out of the junk folder: what the AI took for no spam is only marked, its sender not
// learned; what it took for spam is a correction, learned.
func TestLearnCorrectionsOnly(t *testing.T) {
	st, _ := store.OpenStore(t.TempDir())
	st.Add([]*store.Mail{
		{ID: "a", Account: "x", Folder: "Spam", FromAddr: "shop@confirmed.example", Classified: true},
		{ID: "b", Account: "x", Folder: "Spam", FromAddr: "friend@corrected.example", Classified: true, Spam: true},
	})
	f := &Filter{Cfg: &config.ConfigFile{Path: filepath.Join(t.TempDir(), "config.yaml")}, Store: st, Log: log.New(io.Discard, "", 0)}
	if _, _, _, err := f.MarkSpamEach([]string{"a", "b"}, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	if v := st.Learned().Verdict(store.Mail{FromAddr: "shop@confirmed.example"}); v != "" {
		t.Errorf("confirmed sender learned: %q", v)
	}
	if v := st.Learned().Verdict(store.Mail{FromAddr: "friend@corrected.example"}); v != "ham" {
		t.Errorf("corrected sender not learned: %q", v)
	}
	if m, _ := st.Get("a"); m.Marked != "ham" {
		t.Errorf("confirmed mail not marked: %+v", m)
	}
	if l := st.Learned(); len(l.Ham) != 1 {
		t.Errorf("examples: %d, want the correction only", len(l.Ham))
	}
}

// Learned are the ticks changed by hand only: of a press on many, the one ticked by hand.
func TestLearnByHandOnly(t *testing.T) {
	st, _ := store.OpenStore(t.TempDir())
	st.Add([]*store.Mail{
		{ID: "a", Account: "x", Folder: "Spam", FromAddr: "as@came.example", Classified: true},
		{ID: "b", Account: "x", Folder: "Spam", FromAddr: "by@hand.example", Classified: true, Spam: true},
	})
	f := &Filter{Cfg: &config.ConfigFile{Path: filepath.Join(t.TempDir(), "config.yaml")}, Store: st, Log: log.New(io.Discard, "", 0)}
	if _, _, _, err := f.MarkSpamEach([]string{"a", "b"}, false, []string{"b"}, nil); err != nil {
		t.Fatal(err)
	}
	if v := st.Learned().Verdict(store.Mail{FromAddr: "as@came.example"}); v != "" {
		t.Errorf("left as it came, learned: %q", v)
	}
	if v := st.Learned().Verdict(store.Mail{FromAddr: "by@hand.example"}); v != "ham" {
		t.Errorf("ticked by hand, not learned: %q", v)
	}
	if m, _ := st.Get("a"); m.Marked != "ham" {
		t.Errorf("not marked: %+v", m)
	}
	// Marked as spam as it came: moved and marked, not learned.
	st.Add([]*store.Mail{{ID: "c", Account: "x", Folder: "INBOX", FromAddr: "ai@spam.example", Classified: true, Spam: true}})
	f.MarkSpamEach([]string{"c"}, true, []string{}, nil)
	if v := st.Learned().Verdict(store.Mail{FromAddr: "ai@spam.example"}); v != "" {
		t.Errorf("the AI's spam confirmed, learned: %q", v)
	}
	if m, _ := st.Get("c"); m.Marked != "spam" {
		t.Errorf("spam not marked: %+v", m)
	}
}

// Stopped, a run ends between mailboxes: none read after, nothing done on its own, no error kept.
func TestStopARun(t *testing.T) {
	acc := imapServer(t, couponMail)
	acc.Folders = []string{"INBOX"}
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: filepath.Join(dir, "config.yaml")}
	cfg.Change(func(c *config.Config) error { c.Accounts = []config.Account{acc}; return nil })
	st, _ := store.OpenStore(dir)
	f := &Filter{Cfg: cfg, Store: st, Log: log.New(io.Discard, "", 0), Wakeup: make(chan struct{}, 1)}
	if f.Stop() {
		t.Error("stopped with nothing under way")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("run: %v", err)
	}
	if n := len(st.All(func(*store.Mail) bool { return true })); n != 0 {
		t.Errorf("%d mails read after the stop", n)
	}
}

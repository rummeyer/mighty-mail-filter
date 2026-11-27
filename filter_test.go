package main

import (
	"testing"
	"time"
)

func TestPlanAdmits(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	m := &Mail{Account: "Acme", Folder: "INBOX", From: "Amazon.de", FromAddr: "auto@amazon.de", Subject: "Ihre Rechnung", Date: time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local), Classified: true, Category: "order"}
	cases := []struct {
		name string
		plan Plan
		want bool
	}{
		{"all", Plan{}, true},
		{"account", Plan{Accounts: []string{"acme"}}, true},
		{"other account", Plan{Accounts: []string{"Private"}}, false},
		{"since", Plan{Since: "2026-01-01"}, true},
		{"before", Plan{Before: "2026-03-01"}, false},
		{"from", Plan{From: "amazon"}, true},
		{"subject", Plan{Subject: "gutschein"}, false},
		{"category", Plan{Categories: []string{"order", "finance"}}, true},
		{"spam", Plan{Spam: "yes"}, false},
		{"coupon", Plan{Coupon: "expired"}, false},
	}
	for _, c := range cases {
		if got := c.plan.admits(m, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

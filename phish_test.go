package main

import "testing"

func TestHeadOf(t *testing.T) {
	raw := []byte("Authentication-Results: mx.example; dkim=pass header.d=shop.example; spf=pass smtp.mailfrom=shop.example; dmarc=fail header.from=bank.example\r\n" +
		"Authentication-Results: forged; dmarc=pass\r\n" +
		"Message-ID: <abc@shop.example>\r\n")
	h := headOf(raw)
	if h.messageID != "<abc@shop.example>" || h.spf != "pass" || h.dmarc != "fail" {
		t.Errorf("%+v", h)
	}
}

func TestPhish(t *testing.T) {
	j := Learned{Senders: map[string]string{"hostly": "ham", "friend@bank.example": "ham", "@paypal.de": "ham"}}.judge()
	cases := []struct {
		name  string
		m     Mail
		faked bool
	}{
		{"DMARC failed", Mail{From: "Bank", FromAddr: "friend@bank.example", DMARC: "fail"}, true},
		{"a wanted domain named, another's address", Mail{From: "paypal.de Service", FromAddr: "info@paypa1-service.example"}, true},
		{"a domain named not taught", Mail{From: "sylt-travel.de", FromAddr: "info@travel-agency.example"}, false},
		{"a wanted domain named, signed by its own", Mail{From: "paypal.de via Pay", FromAddr: "x@pay.example", Signed: []string{"pay.example"}}, false},
		{"a merchant named by a payment service", Mail{From: "shop.example", FromAddr: "noreply@pay.example", DMARC: "pass"}, false},
		{"a person's name that looks like a domain", Mail{From: "j.doe", FromAddr: "s@office.example"}, false},
		{"the domain named is its own", Mail{From: "Amazon.de", FromAddr: "shipment-tracking@amazon.de"}, false},
		{"the same brand elsewhere", Mail{From: "eBay.de", FromAddr: "ebay@ebay.com"}, false},
		{"a subdomain of the one named", Mail{From: "Booking.com", FromAddr: "noreply@mailer.booking.com"}, false},
		{"a wanted name, unsigned, another domain", Mail{From: "Hostly GmbH", FromAddr: "billing@rechnung-portal.example"}, true},
		{"a wanted name, signed by its domain", Mail{From: "Hostly GmbH", FromAddr: "info@hostly.example", Signed: []string{"hostly.example"}}, false},
		{"a wanted name, its domain unsigned", Mail{From: "Hostly GmbH", FromAddr: "info@hostly.example"}, false},
		{"a wanted name, DMARC passed", Mail{From: "Hostly GmbH", FromAddr: "billing@rechnung-portal.example", DMARC: "pass"}, false},
		{"just an address", Mail{From: "x@y.example", FromAddr: "x@y.example"}, false},
	}
	for _, c := range cases {
		why := j.phish(c.m)
		if (why != "") != c.faked {
			t.Errorf("%s: %q", c.name, why)
		}
	}
}

// A faked mail is never wanted by what was taught — the address, a name or domain — but spam
// taught still holds; and it is spam unless someone said otherwise.
func TestFakedNeverWanted(t *testing.T) {
	j := Learned{Senders: map[string]string{"friend@bank.example": "ham", "@spam.example": "spam", "hostly": "ham"}}.judge()
	forged := Mail{From: "Bank", FromAddr: "friend@bank.example", DMARC: "fail"}
	forged.Phish = j.phish(forged)
	if v := j.verdict(forged); v != "" {
		t.Errorf("forged address wanted: %q", v)
	}
	spam := Mail{From: "x", FromAddr: "a@spam.example", DMARC: "fail"}
	spam.Phish = j.phish(spam)
	if v := j.verdict(spam); v != "spam" {
		t.Errorf("spam taught: %q", v)
	}
	real := Mail{From: "Hostly GmbH", FromAddr: "info@hostly.example", Signed: []string{"hostly.example"}}
	if v := j.verdict(real); v != "ham" {
		t.Errorf("the real one: %q", v)
	}
	if !forged.IsSpam() {
		t.Error("faked, not spam")
	}
	forged.Marked = "ham"
	if forged.IsSpam() {
		t.Error("marked by hand as not spam, still spam")
	}
}

// Read for its headers after a rule had wanted it: faked, it loses the rule's "wanted".
func TestSetHeadUndoesARulesWanted(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rule("Hostly", false); err != nil {
		t.Fatal(err)
	}
	m := &Mail{ID: "a", Account: "A", Folder: "INBOX", From: "Hostly GmbH", FromAddr: "billing@rechnung-portal.example"}
	s.Add([]*Mail{m})
	if got, _ := s.Get("a"); got.Marked != "ham" {
		t.Fatalf("before its headers: %q", got.Marked)
	}
	s.SetHead("a", headInfo{messageID: "<x@y>", dmarc: "none"}, 1234)
	got, _ := s.Get("a")
	if got.Phish == "" || got.Marked != "" || !got.IsSpam() || got.Size != 1234 || got.MessageID != "<x@y>" {
		t.Errorf("%+v", got)
	}
	// The AI has the last word: shown the checks, it says it is no spam.
	s.Update("a", func(m *Mail) { m.Classified, m.Spam = true, false })
	if got, _ := s.Get("a"); got.IsSpam() {
		t.Error("the AI's no spam overruled")
	}
	// Sorted before its headers were read: to be sorted again.
	s.SetHead("a", headInfo{dmarc: "fail"}, 1)
	if got, _ := s.Get("a"); got.Classified {
		t.Error("not to be sorted again")
	}
}

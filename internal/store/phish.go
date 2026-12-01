package store

import (
	"regexp"
	"strings"
)

// Faked senders, told without the AI: what the receiving provider found when it checked the mail
// (SPF, DKIM, DMARC in its Authentication-Results), and what the sender's name claims against the
// address it really comes from. A fake invoice "from" one's hosting provider, sent from a domain
// of its own, is the common case: its name is right, its address is not.

// headInfo is what a mail's headers read here say, beyond the lists: its Message-ID, and what the
// provider's SPF and DMARC checks said.
type HeadInfo struct {
	MessageID string
	Spf       string
	Dmarc     string
}

var (
	ReDMARC = regexp.MustCompile(`(?i)\bdmarc=([a-z]+)`)
	ReSPF   = regexp.MustCompile(`(?i)\bspf=([a-z]+)`)
)

// authResult is a check's result in the topmost Authentication-Results — the one the receiving
// provider added; any below came with the mail and could be made up.
func AuthResult(results string, re *regexp.Regexp) string {
	if m := re.FindStringSubmatch(results); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// reNamedDomain is a domain written in a sender's name: "hostly.example" in "hostly.example Kundenservice".
var reNamedDomain = regexp.MustCompile(`(?i)\b((?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,6})\b`)

// brand is a domain's name without its top level and the levels below the registered one:
// "hostly" for rechnung.hostly.example, "amazon" for amazon.co.uk.
func brand(domain string) string {
	base := VouchDomain("x@" + domain)
	if base == "" {
		base = strings.ToLower(domain)
	}
	return strings.Split(base, ".")[0]
}

// domainOf is the domain of an address, in lower case.
func domainOf(addr string) string {
	at := strings.LastIndex(addr, "@")
	if at < 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(addr[at+1:], ">"))
}

// authenticated says whether the provider found the mail truly from its sender's domain: signed
// by it (DKIM), or DMARC passed.
func authenticated(m Mail) bool {
	if m.DMARC == "pass" {
		return true
	}
	d := domainOf(m.FromAddr)
	for _, s := range m.Signed {
		if s = strings.ToLower(s); s == d || strings.HasSuffix(d, "."+s) {
			return true
		}
	}
	return false
}

// phish says why a mail looks faked, or "" — as "kind|what|…" for the page to say in its
// language:
//   - the provider's DMARC check failed: the sender's own domain disowns it;
//   - neither signed by its domain nor passed DMARC, it claims to be a sender trusted — taught as
//     wanted, or one's own: its name names that domain ("hostly.example" before an address
//     elsewhere), or is a name taught as wanted that its address has nothing of ("Hostly" from
//     billing@x.example).
//
// A mail truly from its domain is never faked for its name: a payment service or a shop
// platform sends in a merchant's name ("shop.example" by pay.example) signed as itself.
func (j judge) phish(m Mail) string {
	domain := domainOf(m.FromAddr)
	if domain == "" {
		return ""
	}
	switch m.DMARC {
	case "fail", "reject", "quarantine":
		return "dmarc|" + domain
	}
	if authenticated(m) {
		return ""
	}
	own := brand(domain)
	name := strings.ToLower(m.From)
	if name != strings.ToLower(m.FromAddr) {
		for _, named := range reNamedDomain.FindAllString(name, -1) {
			b := brand(named)
			if b != "" && b != own && !strings.Contains(domain, b) && j.trusted(named) {
				return "named|" + strings.ToLower(named) + "|" + domain
			}
		}
	}
	for _, r := range j.rules {
		key := r[0]
		if r[1] != "ham" || strings.Contains(key, "@") || len(key) < 3 {
			continue
		}
		if strings.Contains(name, key) && !strings.Contains(domain, strings.ReplaceAll(key, " ", "")) {
			return "name|" + key + "|" + domain
		}
	}
	return ""
}

// trusted says whether a domain is one taught as wanted — by a rule, or by an address of it — or
// one's own.
func (j judge) trusted(domain string) bool {
	base := VouchDomain("x@" + domain)
	if base == "" {
		return false
	}
	if j.own[base] || j.vouch[base] {
		return true
	}
	for _, r := range j.rules {
		if r[1] == "ham" && strings.HasPrefix(r[0], "@") && VouchDomain("x"+r[0]) == base {
			return true
		}
	}
	return false
}

// SetHead keeps what a mail's headers say, read for it after it was known, and judges it anew:
// a mail that turns out faked loses a "wanted" a sender's rule gave it.
func (s *Store) SetHead(id string, h HeadInfo, size uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.mails[id]
	if !ok {
		return
	}
	m.MessageID, m.SPF, m.DMARC, m.Size, m.HeadChecked = h.MessageID, h.Spf, h.Dmarc, size, true
	j := s.learned.judge()
	m.Phish = j.phish(*m)
	// Sorted before its headers were read: sorted again at the next Sortieren, the AI shown them.
	if m.Phish != "" && m.Classified {
		m.Classified = false
	}
	if m.Phish != "" && m.Marked == "ham" {
		clean := *m
		clean.Phish = ""
		if j.verdict(clean) == "ham" { // a rule's doing, not someone's for this mail
			m.Marked = j.verdict(*m)
		}
	}
}

// rephish judges every mail anew for being faked: the rules taught as wanted changed.
func (s *Store) rephish() {
	j := s.learned.judge()
	for _, m := range s.mails {
		if m.HeadChecked {
			m.Phish = j.phish(*m)
		}
	}
}

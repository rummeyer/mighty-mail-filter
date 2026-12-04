package filter

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"mighty-mail-filter/internal/config"
)

// Opting out of the weekly review or the daily digest, one mailbox at a time, from the mail
// itself: a link with a token for that mailbox and that mail only — made with a key of this
// machine's, so nobody can make one for another — and List-Unsubscribe headers, so that a mail
// program's own button does it in one click (RFC 8058).

// Kinds of mail one opts out of.
const (
	OptOutReview = "review"
	OptOutDigest = "digest"
)

// optOutKeyFile is the key the tokens are made with, beside the settings: made once, kept.
const optOutKeyFile = "mighty-mail-filter-optout.key"

// optOutKey is the key, made the first time it is needed.
func (f *Filter) optOutKey() ([]byte, error) {
	path := filepath.Join(f.Cfg.Dir(), optOutKeyFile)
	if key, err := os.ReadFile(path); err == nil && len(key) >= 32 {
		return key, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, os.WriteFile(path, key, 0o600)
}

// optOutToken is the token of a mailbox and a kind of mail.
func (f *Filter) optOutToken(account, kind string) (string, error) {
	key, err := f.optOutKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(kind + "\x00" + account))
	return hex.EncodeToString(mac.Sum(nil))[:40], nil
}

// OptOutURL is the link to opt a mailbox out of a kind of mail, on the page's address; "" when
// there is none to link to.
func (f *Filter) OptOutURL(cfg *config.Config, account, kind string) string {
	base := strings.TrimRight(home(cfg), "/")
	if base == "" {
		return ""
	}
	token, err := f.optOutToken(account, kind)
	if err != nil {
		return ""
	}
	q := url.Values{"a": {account}, "k": {kind}, "t": {token}}
	return base + "/unsubscribe?" + q.Encode()
}

// ValidOptOut says whether a token is the one of the mailbox and the kind.
func (f *Filter) ValidOptOut(account, kind, token string) bool {
	if kind != OptOutReview && kind != OptOutDigest {
		return false
	}
	want, err := f.optOutToken(account, kind)
	return err == nil && token != "" && hmac.Equal([]byte(want), []byte(token))
}

// OptOut takes a mailbox off a kind of mail — as unticking it under its settings does.
func (f *Filter) OptOut(account, kind string) error {
	found := false
	err := f.Cfg.Change(func(c *config.Config) error {
		for i := range c.Accounts {
			if c.Accounts[i].Name != account {
				continue
			}
			found = true
			switch kind {
			case OptOutReview:
				c.Accounts[i].Review = new(false)
			case OptOutDigest:
				c.Accounts[i].Digest = new(false)
			}
		}
		return nil
	})
	if err == nil && !found {
		err = errors.New("no such mailbox")
	}
	if err == nil {
		f.Log.Printf("%s: opted out of the %s, from the mail", account, map[string]string{OptOutReview: "weekly review", OptOutDigest: "daily digest"}[kind])
	}
	return err
}

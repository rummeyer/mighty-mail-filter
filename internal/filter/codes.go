package filter

import (
	"regexp"
	"strings"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// Verification and one-time codes: a mail to type a code from, worthless after minutes — gone
// to the trash once read and an hour old. Known by the AI's word, or for mails it sorted before it
// was asked, by a code word in the subject with a code beside it.

// codeAge is how old a code's mail must be, read, to go.
const codeAge = time.Hour

// codeWords name a code's mail, in a subject or the text's beginning.
var codeWords = []string{
	"verifizierungscode", "verification code", "bestätigungscode", "confirmation code", "sicherheitscode",
	"security code", "einmalcode", "einmalpasswort", "einmal-passwort", "one-time code", "one-time password",
	"one time password", "anmeldecode", "login code", "log-in code", "sign-in code", "authentifizierungscode",
	"authentication code", "verifikationscode", "zugangscode", "2fa", "otp", "dein code", "ihr code", "your code",
}

// codeToken is a code as such mails give it: 4 to 8 digits, maybe split in two.
var codeToken = regexp.MustCompile(`(^|[^0-9A-Za-z])[0-9]{3,4}[ -]?[0-9]{1,4}([^0-9A-Za-z]|$)`)

// IsCode says whether a mail is a code's: by the AI, or by its words and a code in it.
func IsCode(m store.Mail) bool {
	if m.Code {
		return true
	}
	switch m.Category {
	case "personal", "work", "finance", "travel":
		return false // a person's mail, a statement or a booking naming a code is no code's mail
	}
	head := strings.ToLower(m.Subject + "\n" + store.Cut(m.Snippet, 300))
	for _, w := range codeWords {
		if strings.Contains(head, w) {
			return codeToken.MatchString(m.Subject + "\n" + store.Cut(m.Snippet, 300))
		}
	}
	return false
}

// CodeGone says whether a code's mail goes now: read, an hour old, not flagged, kept as important,
// spam, or in the junk folder or trash already.
func CodeGone(cfg *config.Config, m store.Mail, now time.Time) bool {
	if !m.Seen || m.Flagged || m.Keep != "" || m.IsSpam() || config.InJunk(cfg, &m) || !m.Date.Before(now.Add(-codeAge)) {
		return false
	}
	if a, ok := cfg.Account(m.Account); ok && m.Folder == a.Trash {
		return false
	}
	return IsCode(m)
}

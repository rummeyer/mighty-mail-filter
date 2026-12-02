package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"

	"golang.org/x/crypto/bcrypt"
)

// dummyHash is a hash to check a password against for a name not known.
var dummyHash = sync.OnceValue(func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("no one"), bcrypt.DefaultCost)
	return string(h)
})

// session is a login: whose, and until when.
type session struct {
	User  string    `json:"user"`
	Until time.Time `json:"until"`
}

// readSessions reads the logins kept; those of before users — an until only — are the legacy
// admin's.
func readSessions(path string) map[string]session {
	out := map[string]session{}
	var raw map[string]json.RawMessage
	if store.ReadJSON(path, &raw) != nil {
		return out
	}
	for k, v := range raw {
		var s session
		if json.Unmarshal(v, &s) == nil && !s.Until.IsZero() {
			out[k] = s
			continue
		}
		var until time.Time
		if json.Unmarshal(v, &until) == nil {
			out[k] = session{User: config.LegacyAdmin, Until: until}
		}
	}
	return out
}

// who is the user a request is from: anyone at all, an admin, when there are no users; else
// the one logged in, if still a user.
func (s *server) who(r *http.Request) (config.User, bool) {
	cfg, err := s.cfg.Read()
	if err != nil {
		return config.User{}, false
	}
	home := atHome(s.clientIP(r))
	// No users: the page needs no login — at home. From outside, nobody gets in so.
	if len(cfg.Users) == 0 {
		return config.User{Admin: true}, home
	}
	name, ok := s.sessionUser(r)
	if !ok {
		return config.User{}, false
	}
	u, ok := cfg.User(name)
	// From outside, a user with 2FA only: a session begun at home does not count there without.
	if ok && !home && u.TOTP == "" {
		return config.User{}, false
	}
	return u, ok
}

// sessionUser is whose login a request carries, if one still valid.
func (s *server) sessionUser(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := tokenKey(c.Value)
	ses, ok := s.sessions[key]
	if ok && time.Now().After(ses.Until) {
		delete(s.sessions, key)
		s.saveSessions()
		return "", false
	}
	return ses.User, ok
}

// scope is the mailbox a request is held to: "" for an admin, all of them.
func (s *server) scope(r *http.Request) string {
	u, _ := s.who(r)
	if u.Admin {
		return ""
	}
	if u.Account == "" {
		return "\x00" // none: sees nothing
	}
	return u.Account
}

// sees narrows a choice of mails to those of the mailbox a request is held to.
func (s *server) sees(r *http.Request, pick func(*store.Mail) bool) func(*store.Mail) bool {
	acc := s.scope(r)
	if acc == "" {
		return pick
	}
	return func(m *store.Mail) bool { return m.Account == acc && pick(m) }
}

// owned are the IDs of mails of the mailbox a request is held to.
func (s *server) owned(r *http.Request, ids []string) []string {
	acc := s.scope(r)
	if acc == "" {
		return ids
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		m, ok := s.store.Get(id)
		return !ok || m.Account != acc
	})
}

// adminOnly lets a call through for an admin only.
func (s *server) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u, ok := s.who(r); !ok || !u.Admin {
			fail(w, http.StatusForbidden, errors.New(say(r, "nur für Admins", "admins only")))
			return
		}
		h(w, r)
	}
}

// userOut is a user as the settings page gets and sends it: the password only as set or not —
// sent, only when given anew.
type userOut struct {
	Name        string `json:"name"`
	Was         string `json:"was,omitempty"`
	Admin       bool   `json:"admin"`
	Account     string `json:"account"`
	Password    string `json:"password,omitempty"`
	HasPassword bool   `json:"hasPassword"`
	HasTOTP     bool   `json:"hasTOTP"` // an authenticator set up: never its secret
}

func usersOut(cfg *config.Config) []userOut {
	out := []userOut{}
	for _, u := range cfg.Users {
		out = append(out, userOut{Name: u.Name, Was: u.Name, Admin: u.Admin, Account: u.Account, HasPassword: u.Password != "", HasTOTP: u.TOTP != ""})
	}
	return out
}

// usersChange is what saving the users came to: who is renamed, whose password changed or who
// is gone — their logins end.
type usersChange struct {
	renamed map[string]string
	ended   map[string]bool
}

// setUsers takes the users as the page sends them: new passwords hashed, the others kept.
func setUsers(r *http.Request, cfg *config.Config, in []userOut) (usersChange, error) {
	ch := usersChange{renamed: map[string]string{}, ended: map[string]bool{}}
	old := map[string]config.User{}
	for _, u := range cfg.Users {
		old[u.Name] = u
		ch.ended[u.Name] = true // unless kept below
	}
	var users []config.User
	for _, u := range in {
		nu := config.User{Name: strings.TrimSpace(u.Name), Admin: u.Admin, Account: strings.TrimSpace(u.Account)}
		if nu.Admin {
			nu.Account = ""
		}
		prev, had := old[u.Was]
		if had {
			nu.TOTP = prev.TOTP // the authenticator stays with the user, renamed or not
		}
		switch {
		case u.Password != "":
			if len(u.Password) < 10 {
				return ch, errors.New(say(r, nu.Name+": das Passwort braucht mindestens 10 Zeichen", nu.Name+": the password needs at least 10 characters"))
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(u.Password), bcrypt.DefaultCost)
			if err != nil {
				return ch, err
			}
			nu.Password = string(hash)
		case had:
			nu.Password = prev.Password
			delete(ch.ended, u.Was) // same password: still logged in
			if u.Was != nu.Name {
				ch.renamed[u.Was] = nu.Name
			}
		}
		users = append(users, nu)
	}
	cfg.Users = users
	return ch, nil
}

// usersErrorDE is checkUsers' complaint in German.
func usersErrorDE(err error) string {
	msg := err.Error()
	for en, de := range map[string]string{
		"a user needs a name":                "ein Benutzer braucht einen Namen",
		"two users named ":                   "zwei Benutzer heißen ",
		": a password is needed":             ": ein Passwort fehlt",
		": a mailbox is needed":              ": ein Postfach fehlt",
		"one user at least must be an admin": "mindestens ein Benutzer muss Admin sein",
	} {
		msg = strings.Replace(msg, en, de, 1)
	}
	return msg
}

// applyUsers ends the logins of users gone or given a new password — but the asker's own — and
// moves the renamed ones' to their new name.
func (s *server) applyUsers(ch usersChange, keep string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, ses := range s.sessions {
		if to, ok := ch.renamed[ses.User]; ok {
			ses.User = to
			s.sessions[k] = ses
		} else if ch.ended[ses.User] && k != keep {
			delete(s.sessions, k)
		}
	}
	s.saveSessions()
}

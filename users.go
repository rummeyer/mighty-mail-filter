package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Users: who may log in to the page, each with a password of their own. An admin sees and does
// everything; anyone else only the Spam, Automails and Aufräumen tabs, of the one mailbox given
// them — the server holds them to it, whatever a page asks for. Without users, the page asks no
// one, at home only, as before.

// User is one who logs in to the page.
type User struct {
	Name     string `yaml:"name"`
	Password string `yaml:"password,omitempty"` // bcrypt
	Admin    bool   `yaml:"admin,omitempty"`
	// Account is the mailbox one not an admin works with.
	Account string `yaml:"account,omitempty"`
}

// dummyHash is a hash to check a password against for a name not known.
var dummyHash = sync.OnceValue(func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("no one"), bcrypt.DefaultCost)
	return string(h)
})

// legacyAdmin is the name the one page password of before becomes, as a user.
const legacyAdmin = "Admin"

// moveLegacyPassword makes the one page password of before an admin's of that name.
func (c *Config) moveLegacyPassword() {
	if c.Web.Password != "" && len(c.Users) == 0 {
		c.Users = []User{{Name: legacyAdmin, Password: c.Web.Password, Admin: true}}
	}
	c.Web.Password = ""
}

// user is the user of that name.
func (c *Config) user(name string) (User, bool) {
	for _, u := range c.Users {
		if u.Name == name {
			return u, true
		}
	}
	return User{}, false
}

// checkUsers says what is wrong with the users, if anything: names given once, a password
// each, an admin among them, and a mailbox for each who is not one.
func (c *Config) checkUsers() error {
	if len(c.Users) == 0 {
		return nil
	}
	seen := map[string]bool{}
	admin := false
	for _, u := range c.Users {
		switch {
		case u.Name == "":
			return errors.New("a user needs a name")
		case seen[u.Name]:
			return errors.New("two users named " + u.Name)
		case u.Password == "":
			return errors.New(u.Name + ": a password is needed")
		case !u.Admin && !c.hasAccount(u.Account):
			return errors.New(u.Name + ": a mailbox is needed")
		}
		seen[u.Name] = true
		admin = admin || u.Admin
	}
	if !admin {
		return errors.New("one user at least must be an admin")
	}
	return nil
}

func (c *Config) hasAccount(name string) bool {
	_, ok := c.account(name)
	return ok && name != ""
}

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
	if readJSON(path, &raw) != nil {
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
			out[k] = session{User: legacyAdmin, Until: until}
		}
	}
	return out
}

// who is the user a request is from: anyone at all, an admin, when there are no users; else
// the one logged in, if still a user.
func (s *server) who(r *http.Request) (User, bool) {
	cfg, err := s.cfg.read()
	if err != nil {
		return User{}, false
	}
	if len(cfg.Users) == 0 {
		return User{Admin: true}, true
	}
	name, ok := s.sessionUser(r)
	if !ok {
		return User{}, false
	}
	return cfg.user(name)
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
func (s *server) sees(r *http.Request, pick func(*Mail) bool) func(*Mail) bool {
	acc := s.scope(r)
	if acc == "" {
		return pick
	}
	return func(m *Mail) bool { return m.Account == acc && pick(m) }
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
}

func usersOut(cfg *Config) []userOut {
	out := []userOut{}
	for _, u := range cfg.Users {
		out = append(out, userOut{Name: u.Name, Was: u.Name, Admin: u.Admin, Account: u.Account, HasPassword: u.Password != ""})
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
func setUsers(r *http.Request, cfg *Config, in []userOut) (usersChange, error) {
	ch := usersChange{renamed: map[string]string{}, ended: map[string]bool{}}
	old := map[string]User{}
	for _, u := range cfg.Users {
		old[u.Name] = u
		ch.ended[u.Name] = true // unless kept below
	}
	var users []User
	for _, u := range in {
		nu := User{Name: strings.TrimSpace(u.Name), Admin: u.Admin, Account: strings.TrimSpace(u.Account)}
		if nu.Admin {
			nu.Account = ""
		}
		prev, had := old[u.Was]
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

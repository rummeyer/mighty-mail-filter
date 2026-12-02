package config

import (
	"errors"
	"strings"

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
	// TOTP is the secret of the user's authenticator app, base32: set, its code is asked after
	// the password. Set up and removed on its own, never sent to the page.
	TOTP string `yaml:"totp,omitempty"`
}

// legacyAdmin is the name the one page password of before becomes, as a user.
const LegacyAdmin = "Admin"

// moveLegacyPassword makes the one page password of before an admin's of that name.
func (c *Config) moveLegacyPassword() {
	if c.Web.Password != "" && len(c.Users) == 0 {
		c.Users = []User{{Name: LegacyAdmin, Password: c.Web.Password, Admin: true}}
	}
	c.Web.Password = ""
}

// user is the user of that name.
func (c *Config) User(name string) (User, bool) {
	for _, u := range c.Users {
		if u.Name == name {
			return u, true
		}
	}
	// Typed — from outside the name is not chosen from a list: as written, but for case and
	// spaces around it (2.12.2026: four tries refused for one capital letter, or a space).
	name = strings.TrimSpace(name)
	for _, u := range c.Users {
		if strings.EqualFold(u.Name, name) {
			return u, true
		}
	}
	return User{}, false
}

// checkUsers says what is wrong with the users, if anything: names given once, a password
// each, an admin among them, and a mailbox for each who is not one.
func (c *Config) CheckUsers() error {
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
	_, ok := c.Account(name)
	return ok && name != ""
}

func SetPassword(cfg *ConfigFile, password string) error {
	if len(password) < 10 {
		return errors.New("the password needs at least 10 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	// The first admin's password; without users, an admin of that name is made.
	return cfg.Change(func(c *Config) error {
		for i := range c.Users {
			if c.Users[i].Admin {
				c.Users[i].Password = string(hash)
				return nil
			}
		}
		c.Users = append(c.Users, User{Name: LegacyAdmin, Password: string(hash), Admin: true})
		return nil
	})
}

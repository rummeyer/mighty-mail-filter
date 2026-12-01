package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

// askPassword sets the page's password from the terminal, typed twice and not shown:
// it never travels over the network, so nobody else at home can set it first.
func askPassword(cfg *configFile) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("--set-password needs a terminal")
	}
	fmt.Fprint(os.Stderr, "New password (at least 10 characters): ")
	first, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, "Again: ")
	second, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	if string(first) != string(second) {
		return errors.New("the two differ — nothing changed")
	}
	return setPassword(cfg, string(first))
}

func setPassword(cfg *configFile, password string) error {
	if len(password) < 10 {
		return errors.New("the password needs at least 10 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	// The first admin's password; without users, an admin of that name is made.
	return cfg.change(func(c *Config) error {
		for i := range c.Users {
			if c.Users[i].Admin {
				c.Users[i].Password = string(hash)
				return nil
			}
		}
		c.Users = append(c.Users, User{Name: legacyAdmin, Password: string(hash), Admin: true})
		return nil
	})
}

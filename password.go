package main

import (
	"errors"
	"fmt"
	"os"

	"mighty-mail-filter/internal/config"

	"golang.org/x/term"
)

// askPassword sets the page's password from the terminal, typed twice and not shown:
// it never travels over the network, so nobody else at home can set it first.
func askPassword(cfg *config.ConfigFile) error {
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
	return config.SetPassword(cfg, string(first))
}

package foundation

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

// AskPassword reads a new password for a command such as "make an admin". It
// asks twice and does not show what is typed. For scripts, the environment
// variable named env is used when it is set. Passwords never go in the
// command itself: those end up in the shell history.
//
//	pass, err := foundation.AskPassword("Password admin", "ADMIN_PASSWORD")
func AskPassword(label, env string) (string, error) {
	if v := os.Getenv(env); env != "" && v != "" {
		return v, nil
	}
	fd := int(os.Stdin.Fd()) // #nosec G115 -- a file descriptor is small
	if !term.IsTerminal(fd) {
		// piped input: one line, asked once
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if err == nil {
				err = errors.New("no password given")
			}
			return "", err
		}
		return line, nil
	}
	ask := func(s string) (string, error) {
		fmt.Print(s)
		b, err := term.ReadPassword(fd)
		fmt.Println()
		return string(b), err
	}
	first, err := ask(label + ": ")
	if err != nil {
		return "", err
	}
	again, err := ask(label + " (2x): ")
	if err != nil {
		return "", err
	}
	if first == "" || first != again {
		return "", errors.New("the two passwords are empty or not the same")
	}
	return first, nil
}

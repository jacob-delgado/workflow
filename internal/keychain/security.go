// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// itemNotFound is the status security exits with when the keychain holds no
// such item (errSecItemNotFound).
const itemNotFound = 44

// securityPath is macOS's own security, run by its path and never looked up
// on PATH, where a program of the same name earlier on it would be handed
// every secret on its input.
const securityPath = "/usr/bin/security"

// maxLine is the longest command line security reads whole from its input, its
// newline included; it would read the rest of a longer one as a second command.
const maxLine = 4095

// errNoHome reports a user database that names no home directory for the
// user running this program, so no keychain of theirs can be found.
var errNoHome = errors.New("the user database names no home directory for the current user")

// security is the macOS keychain, reached through its built-in security run
// by run, for the user currentUser finds. security finds the user's keychain
// search list and default keychain through preferences under $HOME, so each
// run is handed HOME set to the account's own home directory as the user
// database gives it, not the one this process inherited: a redirected HOME, a
// test's or a tool's, would otherwise point security at another keychain or
// at none. A lookup that fails, or names no home, fails the run closed rather
// than fall back on the inherited HOME.
type security struct {
	run         Runner
	currentUser UserLookup
}

var _ backend = security{}

// store saves secret for account under service. security runs with -i,
// reading the command that stores the secret from its standard input, so the
// secret is never one of the program's arguments. The secret is then read
// back, since whether security -i exits 0 after a command it failed cannot be
// relied on. The cost is one more run of security per store.
func (s security) store(ctx context.Context, service Service, account, secret string) error {
	line, err := storeLine(service, account, secret)
	if err != nil {
		return err
	}

	home, err := s.home()
	if err != nil {
		return failed("security", ErrNotKept, err)
	}

	_, err = s.security(ctx, home, []string{"-i"}, []byte(line))
	if err != nil {
		return failed("security", ErrNotKept, err)
	}

	return holds(ctx, "security", s.lookup(home, service, account), service, secret)
}

// find is the secret kept for account under service, ErrNotStored where
// security finds none, and ErrNotRead for any other failure.
func (s security) find(ctx context.Context, service Service, account string) (string, error) {
	home, err := s.home()
	if err != nil {
		return "", failed("security", ErrNotRead, err)
	}

	output, err := s.lookup(home, service, account)(ctx)
	if code, _, exited := proc.Failure(err); exited && code == itemNotFound {
		return "", fmt.Errorf("%w: %s", ErrNotStored, service)
	}

	if err != nil {
		return "", failed("security", ErrNotRead, err)
	}

	return strings.TrimRight(string(output), "\n"), nil
}

// findBorrowed is the secret go-keyring keeps for account under service,
// found as find finds one and decoded as go-keyring reads it back.
func (s security) findBorrowed(ctx context.Context, service Service, account string) (string, error) {
	secret, err := s.find(ctx, service, account)
	if err != nil {
		return "", err
	}

	return goKeyringDecoded(strings.TrimSpace(secret))
}

// delete removes the secret kept for account under service; one security
// finds none of is deleted already. Any other failure is ErrNotDeleted, told
// by security's exit status alone, as failed tells a store's.
func (s security) delete(ctx context.Context, service Service, account string) error {
	home, err := s.home()
	if err != nil {
		return failed("security", ErrNotDeleted, err)
	}

	_, err = s.security(ctx, home, []string{"delete-generic-password", "-a", account, "-s", string(service)}, nil)
	if code, _, exited := proc.Failure(err); exited && code == itemNotFound {
		return nil
	}

	if err != nil {
		return failed("security", ErrNotDeleted, err)
	}

	return nil
}

// lookup is the run of security, under home, that finds the secret kept for
// account under service.
func (s security) lookup(home accountHome, service Service, account string) func(ctx context.Context) ([]byte, error) {
	return func(ctx context.Context) ([]byte, error) {
		return s.security(ctx, home, []string{"find-generic-password", "-a", account, "-s", string(service), "-w"}, nil)
	}
}

// accountHome is the home directory of the user running this program, as the
// user database gives it.
type accountHome string

// home is the account's own home directory, as currentUser finds it: the
// lookup's own failure where it fails, and errNoHome where it names none.
func (s security) home() (accountHome, error) {
	current, err := s.currentUser()
	if err != nil {
		return "", fmt.Errorf("looking up the current user, whose home holds their keychain: %w", err)
	}

	if current.HomeDir == "" {
		return "", errNoHome
	}

	return accountHome(current.HomeDir), nil
}

// security runs security with args, input on its standard input, and HOME
// set to home, bounded as every run of a keychain's program is.
func (s security) security(ctx context.Context, home accountHome, args []string, input []byte) ([]byte, error) {
	program := proc.Command{Name: "security", Path: securityPath, Args: args, Env: []string{"HOME=" + string(home)}}

	return bounded(ctx, s.run, program, input)
}

// storeLine is security's command line that saves secret for account under
// service, updating an existing entry (-U) rather than adding a second one.
// The service is quoted too, since a Jira token's names the address it is for.
// The item refuses a name or an account holding a line break before the
// line is made.
func storeLine(service Service, account, secret string) (string, error) {
	if strings.ContainsAny(secret, notOneLine) {
		return "", fmt.Errorf("%w: it holds a line break or a NUL byte", ErrSecretNotOneLine)
	}

	line := "add-generic-password -U -a " + quoted(account) + " -s " + quoted(string(service)) +
		" -w " + quoted(secret) + "\n"
	if len(line) > maxLine {
		return "", fmt.Errorf("%w: it is longer than the %d bytes security reads", ErrSecretNotOneLine, maxLine)
	}

	return line, nil
}

// quoted is value as one argument on security's command line: in double
// quotes, with each backslash and double quote escaped by a backslash, which
// security's own parser removes again.
func quoted(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

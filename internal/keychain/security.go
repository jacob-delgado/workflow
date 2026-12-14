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

// ErrSecretNotOneLine reports a secret that cannot travel on one line of
// security's input: one holding a line break or a NUL byte, or one longer than
// the line security reads.
var ErrSecretNotOneLine = errors.New("the secret cannot be handed to security on one line")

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

// security is the macOS keychain, reached through its built-in security run
// by run.
type security struct {
	run Runner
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

	_, err = s.security(ctx, []string{"-i"}, []byte(line))
	if err != nil {
		return failed(ErrNotKept, err)
	}

	return s.holds(ctx, service, account, secret)
}

// failed is why security did not do what it was asked, as outcome, told by
// its exit status alone and never in its words: a store hands it the secret
// on its input, and what it prints as it fails can quote that input back.
func failed(outcome, err error) error {
	if code, _, exited := proc.Failure(err); exited {
		return fmt.Errorf("%w: security exited with status %d", outcome, code)
	}

	return fmt.Errorf("%w: %w", outcome, err)
}

// find is the secret kept for account under service, ErrNotStored where
// security finds none, and ErrNotRead for any other failure.
func (s security) find(ctx context.Context, service Service, account string) (string, error) {
	output, err := s.lookup(ctx, service, account)
	if code, _, exited := proc.Failure(err); exited && code == itemNotFound {
		return "", fmt.Errorf("%w: %s", ErrNotStored, service)
	}

	if err != nil {
		return "", failed(ErrNotRead, err)
	}

	return strings.TrimRight(string(output), "\n"), nil
}

// delete removes the secret kept for account under service; one security
// finds none of is deleted already. Any other failure is ErrNotDeleted, told
// by security's exit status alone, as failed tells a store's.
func (s security) delete(ctx context.Context, service Service, account string) error {
	_, err := s.security(ctx, []string{"delete-generic-password", "-a", account, "-s", string(service)}, nil)
	if code, _, exited := proc.Failure(err); exited && code == itemNotFound {
		return nil
	}

	if err != nil {
		return failed(ErrNotDeleted, err)
	}

	return nil
}

// lookup runs security to find the secret kept for account under service.
func (s security) lookup(ctx context.Context, service Service, account string) ([]byte, error) {
	args := []string{"find-generic-password", "-a", account, "-s", string(service), "-w"}

	return s.security(ctx, args, nil)
}

// holds reports an item that does not hold secret for account, read back, as
// ErrNotKept alone: told by the read's exit status, as failed tells it, or by
// the mismatch, never with what the item holds or secret in the error. It is
// never find's ErrNotRead or ErrNotStored, which a caller may answer by saving
// again once the keychain is unlocked: the store has been made by now, and
// one that spent something to make it, as a Slack refresh spends its refresh
// token, cannot be made again.
func (s security) holds(ctx context.Context, service Service, account, secret string) error {
	output, err := s.lookup(ctx, service, account)
	if err != nil {
		return failed(fmt.Errorf("%w: reading it back", ErrNotKept), err)
	}

	if strings.TrimRight(string(output), "\n") != secret {
		return fmt.Errorf("%w: %s holds another secret", ErrNotKept, service)
	}

	return nil
}

// security runs security with args, input on its standard input, bounded as
// proc.Run bounds a quick read whatever ctx is: a store or a read may be asked
// under a context detached from a caller who has left, and a security that
// never answers, one waiting on a locked keychain's unlock dialog say, must not
// hold what waits on it without end. As with proc.Run, only the bound's own
// expiry answers to proc.ErrTimedOut, carried as the context's cause.
func (s security) security(ctx context.Context, args []string, input []byte) ([]byte, error) {
	if s.run == nil {
		return nil, ErrNoRunner
	}

	timedOut := fmt.Errorf("%w after %s", proc.ErrTimedOut, proc.DefaultRunTimeout)

	bounded, cancel := context.WithTimeoutCause(ctx, proc.DefaultRunTimeout, timedOut)
	defer cancel()

	return s.run(bounded, proc.Command{Name: "security", Path: securityPath, Args: args}, input)
}

// notOneLine are the bytes a word on security's input line cannot hold: a
// line break ends the command and begins another, and a NUL cuts it short.
const notOneLine = "\n\x00"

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

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// A login on macOS keeps the Slack user token's secrets in the keychain,
// through macOS's own security and no other: a security earlier on PATH would
// be handed every secret on its input.

import (
	"context"
	"errors"
	"net/http"
	"os/user"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// errNotUsrBinSecurity is a security run from anywhere but /usr/bin.
var errNotUsrBinSecurity = errors.New("not /usr/bin/security")

// securityAt is a fake macOS security that keeps what each store hands it,
// by item, and refuses any run of a program at another path than its own.
type securityAt struct {
	lock sync.Mutex
	kept map[string]string
	ran  []proc.Command
}

// itemNotFound is security's exit status for an item it does not keep.
const itemNotFound = 44

// run answers program as macOS's security does, once it is the one at
// /usr/bin/security.
func (s *securityAt) run(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.ran = append(s.ran, program)
	if program.Path != "/usr/bin/security" {
		return nil, errNotUsrBinSecurity
	}

	if program.Args[0] == "-i" {
		words := securityLine(string(input))
		s.kept[wordAfter(words, "-s")] = wordAfter(words, "-w")

		return nil, nil
	}

	service := wordAfter(program.Args, "-s")

	secret, kept := s.kept[service]
	if !kept {
		return nil, &proc.ExitError{Program: program.Name, Code: itemNotFound}
	}

	if program.Args[0] == "delete-generic-password" {
		delete(s.kept, service)

		return nil, nil
	}

	return []byte(secret + "\n"), nil
}

// securityLine is the words of one line of security's input, as its parser
// reads them: a double-quoted word may hold spaces, and a backslash takes the
// next character as it is.
func securityLine(line string) []string {
	var (
		words           []string
		word            strings.Builder
		quoted, escaped bool
	)

	for _, char := range strings.TrimSuffix(line, "\n") {
		switch {
		case escaped:
			escaped = false

			word.WriteRune(char)
		case char == '\\':
			escaped = true
		case char == '"':
			quoted = !quoted
		case char == ' ' && !quoted:
			words = append(words, word.String())
			word.Reset()
		default:
			word.WriteRune(char)
		}
	}

	return append(words, word.String())
}

// wordAfter is the word after flag in words, or "" where none follows it.
func wordAfter(words []string, flag string) string {
	for at, word := range words[:max(len(words)-1, 0)] {
		if word == flag {
			return words[at+1]
		}
	}

	return ""
}

// onMacOS is macOS reaching its keychain through security, for fred.
func onMacOS(security *securityAt) keychain.Platform {
	return keychain.Platform{
		GOOS: "darwin", Run: security.run,
		CurrentUser: func() (*user.User, error) { return &user.User{Username: "fred"}, nil },
		Getenv:      func(string) string { return "" },
	}
}

func TestSlackLoginRunsSecurityFromUsrBin(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackRenewed}})

	security := &securityAt{kept: map[string]string{}}
	where := clitest.Place{Dir: t.TempDir(), Home: t.TempDir(), Keychain: onMacOS(security)}
	clitest.WriteFile(t, where.Home, slackUserTokenFile)

	var askedLine, askedSecret []string

	prompt := asking([]string{clitest.SlackClientID}, typedLogin(), &askedLine, &askedSecret)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, prompt, "slack", "login")

	// Assert
	if err != nil || len(security.ran) == 0 || !strings.Contains(security.kept[string(keychain.Slack)], renewedRefresh) {
		t.Fatalf("slack login = %v after %d runs of security, %+v; want the pair Slack gave kept in the keychain",
			err, len(security.ran), printed)
	}

	for _, program := range security.ran {
		if program.Path != "/usr/bin/security" {
			t.Errorf("ran %s at %q, want /usr/bin/security", program.Name, program.Path)
		}
	}
}

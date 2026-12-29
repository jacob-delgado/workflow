// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"context"
	"errors"
	"os/user"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// loginName is the login name every fake keychain keeps a secret for.
const loginName = "fred"

// errNotUsrBinSecurity is a security run from anywhere but /usr/bin.
var errNotUsrBinSecurity = errors.New("not /usr/bin/security")

// securityAt is a fake macOS security that keeps what each store hands it,
// by item, and refuses any run of a program at another path than its own;
// with refusal set, it refuses every store with it.
type securityAt struct {
	lock    sync.Mutex
	kept    map[string]string
	ran     []proc.Command
	refusal error
	// afterKeep, where set, is called with each item's service once it is
	// kept.
	afterKeep func(service string)
}

// newSecurity is a fake security that keeps nothing yet.
func newSecurity() *securityAt {
	return &securityAt{kept: map[string]string{}}
}

// holds is how many items the keychain keeps.
func (s *securityAt) holds() int {
	s.lock.Lock()
	defer s.lock.Unlock()

	return len(s.kept)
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

	if program.Args[0] == "-i" && s.refusal != nil {
		return nil, s.refusal
	}

	if program.Args[0] == "-i" {
		words := securityLine(string(input))
		s.kept[wordAfter(words, "-s")] = wordAfter(words, "-w")

		if s.afterKeep != nil {
			s.afterKeep(wordAfter(words, "-s"))
		}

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
		CurrentUser: func() (*user.User, error) {
			return &user.User{Username: loginName, HomeDir: "/Users/" + loginName}, nil
		},
		Getenv: func(string) string { return "" },
	}
}

// runOnMacOS is RunStreams in dir on a macOS whose keychain security keeps.
func runOnMacOS(
	t *testing.T, dir string, security *securityAt, prompt cmdkit.Prompt, args ...string,
) (clitest.Streams, error) {
	t.Helper()

	where := clitest.Place{Dir: dir, Home: clitest.Home(t), Keychain: onMacOS(security)}

	return clitest.RunStreamsAt(t, where, prompt, args...)
}

// keptIn is the secret the keychain keeps under service, or "" for none.
func (s *securityAt) keptIn(service string) string {
	s.lock.Lock()
	defer s.lock.Unlock()

	return s.kept[service]
}

// only is the one item the keychain keeps and the secret in it, or two
// empty strings where it keeps none or more than one.
func (s *securityAt) only() (string, string) {
	s.lock.Lock()
	defer s.lock.Unlock()

	if len(s.kept) != 1 {
		return "", ""
	}

	for service, secret := range s.kept {
		return service, secret
	}

	return "", ""
}

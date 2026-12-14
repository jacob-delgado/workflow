// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"context"
	"os/user"
	"slices"
	"strings"
	"sync"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// secretToolAt is the one secret-tool a Secret Service is reached through.
const secretToolAt = "/usr/bin/secret-tool"

// noSecretService is what secret-tool says on a session bus no Secret
// Service answers on.
const noSecretService = "secret-tool: The name org.freedesktop.secrets was not provided by any .service files"

// secretServiceAt is a fake secret-tool over a Secret Service that keeps
// each item by its attributes, as libsecret finds one; with refusal set, it
// refuses every run with those words. It records every run.
type secretServiceAt struct {
	lock    sync.Mutex
	kept    map[string]string
	ran     []proc.Command
	refusal string
}

// newSecretService is a Secret Service that keeps nothing yet.
func newSecretService() *secretServiceAt {
	return &secretServiceAt{kept: map[string]string{}}
}

// run answers program as secret-tool does, once it is the one at
// /usr/bin/secret-tool: a lookup or a clear of an item it does not keep
// exits 1 and says nothing.
func (s *secretServiceAt) run(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.ran = append(s.ran, program)

	if s.refusal != "" || program.Path != secretToolAt {
		return nil, &proc.ExitError{Program: program.Name, Code: 1, Stderr: s.refusal}
	}

	switch program.Args[0] {
	case "store":
		s.kept[strings.Join(program.Args[2:], " ")] = string(input)
	case "lookup":
		held, kept := s.kept[strings.Join(program.Args[1:], " ")]
		if !kept {
			return nil, &proc.ExitError{Program: program.Name, Code: 1}
		}

		return []byte(held), nil
	default:
		attributes := strings.Join(program.Args[1:], " ")
		if _, kept := s.kept[attributes]; !kept {
			return nil, &proc.ExitError{Program: program.Name, Code: 1}
		}

		delete(s.kept, attributes)
	}

	return nil, nil
}

// storedUnder is the secret kept under service for fred, or "" for none.
func (s *secretServiceAt) storedUnder(service keychain.Service) string {
	s.lock.Lock()
	defer s.lock.Unlock()

	return s.kept["application workflow service "+string(service)+" account "+loginName]
}

// stored reports whether any run stored an item under service.
func (s *secretServiceAt) stored(service keychain.Service) bool {
	s.lock.Lock()
	defer s.lock.Unlock()

	return slices.ContainsFunc(s.ran, func(program proc.Command) bool {
		return program.Args[0] == "store" && slices.Contains(program.Args, string(service))
	})
}

// onLinux is a Linux with secret-tool, reaching the Secret Service through
// service, for fred.
func onLinux(service *secretServiceAt) keychain.Platform {
	return keychain.Platform{
		GOOS: "linux", Run: service.run, Exists: func(path string) bool { return path == secretToolAt },
		CurrentUser: func() (*user.User, error) { return &user.User{Username: loginName}, nil },
		Getenv:      func(string) string { return "" },
	}
}

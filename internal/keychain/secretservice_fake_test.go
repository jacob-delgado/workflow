// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// secretToolPath is the one secret-tool workflow runs, whatever PATH holds.
const secretToolPath = "/usr/bin/secret-tool"

// secretToolProgram is the name secret-tool runs and fails under.
const secretToolProgram = "secret-tool"

// The steps of secret-tool a run asks for, by its first argument.
const (
	storeStep  = "store"
	lookupStep = "lookup"
	clearStep  = "clear"
)

// linux is the system whose keychain is the Secret Service.
const linux = "linux"

// loginName is the login name of the user every test's keychain keeps a
// secret for.
const loginName = "jacob"

// lockedRefusal is what secret-tool says as it refuses to store into a
// locked collection.
const lockedRefusal = "secret-tool: Cannot create an item in a locked collection"

// secretService is a fake secret-tool over a Secret Service that keeps each
// item by its attributes, as libsecret finds one, and answers as the test
// sets it to: a store refused with words, a lookup answering another value
// or failing, a clear failing. It records every run.
type secretService struct {
	lock sync.Mutex
	kept map[string]string
	runs []ran
	// storeRefusal, set, is what each store fails with on standard error.
	storeRefusal string
	// lookupAnswer, set, is what each lookup answers, whatever is kept.
	lookupAnswer string
	// lookupRefusal and clearRefusal, set, are what each lookup or clear
	// fails with on standard error.
	lookupRefusal, clearRefusal string
	// stored, when set, is told of each store as it is kept.
	stored func()
	// answer, when set, is what each lookup answers, whatever else is set.
	answer func() ([]byte, error)
}

// newSecretService is a Secret Service that keeps nothing yet and refuses
// nothing.
func newSecretService() *secretService {
	return &secretService{kept: map[string]string{}}
}

// run answers program as secret-tool does.
func (s *secretService) run(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
	s.lock.Lock()
	s.runs = append(s.runs, ran{program: program, input: string(input)})
	stored := s.stored
	s.lock.Unlock()

	switch program.Args[0] {
	case storeStep:
		return s.store(program.Args[2:], string(input), stored)
	case lookupStep:
		return s.lookup(program.Args[1:])
	default:
		return s.clear(program.Args[1:])
	}
}

// store keeps secret under attributes, or refuses as set.
func (s *secretService) store(attributes []string, secret string, stored func()) ([]byte, error) {
	s.lock.Lock()
	defer func() {
		if stored != nil {
			stored()
		}
	}()
	defer s.lock.Unlock()

	if s.storeRefusal != "" {
		return nil, secretToolSaid(s.storeRefusal)
	}

	s.kept[strings.Join(attributes, "\x00")] = secret

	return nil, nil
}

// lookup answers the secret kept under attributes, or as set.
func (s *secretService) lookup(attributes []string) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	if s.answer != nil {
		return s.answer()
	}

	if s.lookupRefusal != "" {
		return nil, secretToolSaid(s.lookupRefusal)
	}

	if s.lookupAnswer != "" {
		return []byte(s.lookupAnswer), nil
	}

	secret, kept := s.kept[strings.Join(attributes, "\x00")]
	if !kept {
		return nil, secretToolSaid("")
	}

	return []byte(secret), nil
}

// clear forgets the secret kept under attributes, or refuses as set.
func (s *secretService) clear(attributes []string) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	if s.clearRefusal != "" {
		return nil, secretToolSaid(s.clearRefusal)
	}

	key := strings.Join(attributes, "\x00")

	_, kept := s.kept[key]
	if !kept {
		return nil, secretToolSaid("")
	}

	delete(s.kept, key)

	return nil, nil
}

// answerLookup makes each lookup from now on answer as answer does.
func (s *secretService) answerLookup(answer func() ([]byte, error)) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.answer = answer
}

// ran is every run the Secret Service was asked for, in order.
func (s *secretService) ran() []ran {
	s.lock.Lock()
	defer s.lock.Unlock()

	return slices.Clone(s.runs)
}

// holds is how many items the Secret Service keeps.
func (s *secretService) holds() int {
	s.lock.Lock()
	defer s.lock.Unlock()

	return len(s.kept)
}

// secretToolSaid is secret-tool exiting 1 having said words on standard
// error, nothing where they are empty.
func secretToolSaid(words string) error {
	return &proc.ExitError{Program: secretToolProgram, Code: 1, Stderr: words}
}

// onLinux is a Linux with secret-tool, run through run, for jacob.
func onLinux(run keychain.Runner) keychain.Platform {
	return keychain.Platform{
		GOOS: linux, Run: run, Exists: func(path string) bool { return path == secretToolPath },
		CurrentUser: loggedInAs(loginName), Getenv: userIs(""),
	}
}

// secretServiceItem is the Slack item in the Secret Service service fakes,
// found by a probe it answers.
func secretServiceItem(t *testing.T, service *secretService) keychain.Item {
	t.Helper()

	finding, err := keychain.Remembered(onLinux(service.run)).Find(t.Context())
	if err != nil {
		t.Fatalf("finding the Secret Service: %v", err)
	}

	item, err := finding.Item(keychain.Slack)
	if err != nil {
		t.Fatalf("the Secret Service's item: %v", err)
	}

	return item
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"context"
	"os/user"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// The two programs a keychain is reached through, at the one path each is
// run from.
const (
	securityAt   = "/usr/bin/security"
	secretToolAt = "/usr/bin/secret-tool"
)

// itemNotFound is security's exit status for an item it does not keep.
const itemNotFound = 44

// jiraAt is the address the tests keep a Jira token for, and jiraItem the
// item it is kept in.
const (
	jiraAt   = "https://jira.example.com"
	jiraItem = "workflow-jira " + jiraAt
)

// keyring is a fake keychain reached through macOS's security or through
// secret-tool, which keeps each item by its name and records every program
// run and what each was handed on its input; with refusal set, it refuses
// every run, saying refusal on stderr.
type keyring struct {
	lock    sync.Mutex
	kept    map[string]string
	ran     []proc.Command
	inputs  []string
	refusal string
}

// newKeyring is a keychain that keeps nothing yet.
func newKeyring() *keyring {
	return &keyring{kept: map[string]string{}}
}

// refusing is a keychain that refuses every run, saying refusal.
func refusing(refusal string) *keyring {
	return &keyring{kept: map[string]string{}, refusal: refusal}
}

// run answers program as the one at its path does.
func (k *keyring) run(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
	k.lock.Lock()
	defer k.lock.Unlock()

	k.ran = append(k.ran, program)
	k.inputs = append(k.inputs, string(input))

	if k.refusal != "" {
		return nil, &proc.ExitError{Program: program.Name, Code: 1, Stderr: k.refusal}
	}

	if program.Path == securityAt {
		return k.security(program, input)
	}

	return k.secretTool(program, input)
}

// security answers as macOS's security does: -i reads one command that
// stores an item, the others find or delete one by its -s.
func (k *keyring) security(program proc.Command, input []byte) ([]byte, error) {
	if program.Args[0] == "-i" {
		words := securityLine(string(input))
		k.kept[wordAfter(words, "-s")] = wordAfter(words, "-w")

		return nil, nil
	}

	service := wordAfter(program.Args, "-s")

	secret, kept := k.kept[service]
	if !kept {
		return nil, &proc.ExitError{Program: program.Name, Code: itemNotFound}
	}

	if program.Args[0] == "delete-generic-password" {
		delete(k.kept, service)

		return nil, nil
	}

	return []byte(secret + "\n"), nil
}

// secretTool answers as secret-tool does, an item named by its service
// attribute: store keeps its input, lookup prints it, clear removes it, and
// one not kept is a silent exit 1.
func (k *keyring) secretTool(program proc.Command, input []byte) ([]byte, error) {
	service := wordAfter(program.Args, "service")

	switch program.Args[0] {
	case "store":
		k.kept[service] = string(input)
	case "lookup":
		held, kept := k.kept[service]
		if !kept {
			return nil, &proc.ExitError{Program: program.Name, Code: 1}
		}

		return []byte(held), nil
	default:
		_, kept := k.kept[service]
		if !kept {
			return nil, &proc.ExitError{Program: program.Name, Code: 1}
		}

		delete(k.kept, service)
	}

	return nil, nil
}

// keptJira is the secret the keychain keeps in the tests' Jira item, or ""
// for none.
func (k *keyring) keptJira() string {
	k.lock.Lock()
	defer k.lock.Unlock()

	return k.kept[jiraItem]
}

// keptIn is the secret the keychain keeps under service, or "" for none.
func (k *keyring) keptIn(service string) string {
	k.lock.Lock()
	defer k.lock.Unlock()

	return k.kept[service]
}

// keep has the keychain keep secret under service, as an earlier run would
// have.
func (k *keyring) keep(service, secret string) {
	k.lock.Lock()
	defer k.lock.Unlock()

	k.kept[service] = secret
}

// storedJira reports whether any run was handed something to keep under
// the tests' Jira item: security's command, or secret-tool's store of it.
func (k *keyring) storedJira() bool {
	k.lock.Lock()
	defer k.lock.Unlock()

	for at, program := range k.ran {
		if strings.Contains(k.inputs[at], jiraItem) ||
			program.Args[0] == "store" && slices.Contains(program.Args, jiraItem) {
			return true
		}
	}

	return false
}

// arguments are every argument of every program run.
func (k *keyring) arguments() []string {
	k.lock.Lock()
	defer k.lock.Unlock()

	var all []string
	for _, program := range k.ran {
		all = append(all, program.Args...)
	}

	return all
}

// runs is how many programs were run.
func (k *keyring) runs() int {
	k.lock.Lock()
	defer k.lock.Unlock()

	return len(k.ran)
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

// fred answers as the user the keychain keeps every item for.
func fred() (*user.User, error) {
	return &user.User{Username: "fred", HomeDir: "/Users/fred"}, nil
}

// onMacOS is macOS reaching its keychain, kept, through security.
func onMacOS(kept *keyring) keychain.Platform {
	return keychain.Platform{GOOS: "darwin", Run: kept.run, CurrentUser: fred, Getenv: func(string) string { return "" }}
}

// onLinux is a Linux reaching a Secret Service, kept, through secret-tool.
func onLinux(kept *keyring) keychain.Platform {
	return keychain.Platform{
		GOOS: "linux", Run: kept.run, Exists: func(path string) bool { return path == secretToolAt },
		CurrentUser: fred, Getenv: func(string) string { return "" },
	}
}

// withoutSecretTool is a Linux with no secret-tool to reach a keychain by:
// kept is never run.
func withoutSecretTool(kept *keyring) keychain.Platform {
	return keychain.Platform{
		GOOS: "linux", Run: kept.run, Exists: func(string) bool { return false },
		CurrentUser: fred, Getenv: func(string) string { return "" },
	}
}

// homeWithJira is a home directory whose file names the tests' Jira, and a
// directory beside it to run from.
func homeWithJira(t *testing.T, platform keychain.Platform) clitest.Place {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "`+jiraAt+`"}}`)

	return clitest.Place{Dir: t.TempDir(), Home: home, Keychain: platform}
}

// typed is a prompt at a terminal where value is typed at the hidden prompt,
// and no question is answered.
func typed(value string) cmdkit.Prompt {
	return cmdkit.Prompt{Line: clitest.AnswersThenEnds(), Secret: clitest.AnswersThenEnds(value)}
}

// confirming is a prompt at a terminal where yes is typed to the one question
// asked, and no value.
func confirming() cmdkit.Prompt {
	return clitest.Scripted([]string{"y"}, nil)
}

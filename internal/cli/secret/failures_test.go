// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/secret"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// errBroken is a prompt that could not be read.
var errBroken = errors.New("the terminal went away")

func TestSecretSetWithNoFileAndNoAddressIsAConfigurationError(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

	// Assert
	wantExit(t, err, 3)

	if !errors.Is(err, secret.ErrNoAddress) || !strings.Contains(printed.Stderr, "workflow secret set jira <base_url>") {
		t.Errorf("secret set jira = %v, want secret.ErrNoAddress naming the argument to give", err)
	}
}

func TestSecretSetOverAFileThatDoesNotParseIsAConfigurationError(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		home, repository string
	}{
		"the home file":       {home: "{", repository: `{"jira": {"base_url": "` + jiraAt + `"}}`},
		"a repository's file": {home: `{"jira": {"base_url": "` + jiraAt + `"}}`, repository: "{"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := newKeyring()
			where := clitest.HomeAndRepository(t)
			where.Keychain = onMacOS(kept)
			clitest.WriteFile(t, where.Home, tt.home)
			clitest.WriteFile(t, where.Dir, tt.repository)

			// Act
			_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

			// Assert
			wantExit(t, err, 3)

			if kept.runs() != 0 {
				t.Errorf("the keychain was run %d times, want none", kept.runs())
			}
		})
	}
}

func TestSecretSetFromADirectoryThatCannotBeNamedKeepsNothing(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{"jira", "forge"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := newKeyring()
			env := clitest.EnvironmentFor(t, homeWithJira(t, onMacOS(kept)))
			env.WorkingDir = func() (string, error) { return "", clitest.ErrDirectoryGone }

			var stderr bytes.Buffer

			// Act
			err := cli.Execute([]string{"secret", "set", kind}, io.Discard, &stderr, clitest.UnusedPrompt(t), env)

			// Assert
			wantExit(t, err, 1)

			if !strings.Contains(stderr.String(), clitest.WorkdirUnread) || kept.runs() != 0 {
				t.Errorf("stderr = %q, the keychain run %d times; want it to say the directory could not be "+
					"named, nothing run", stderr.String(), kept.runs())
			}
		})
	}
}

func TestSecretSetKeepsNothingWhenTheValueCannotBeRead(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		prompt cmdkit.Prompt
		status int
	}{
		"a prompt that fails": {
			prompt: cmdkit.Prompt{Secret: func(string) (string, error) { return "", errBroken }},
			status: 1,
		},
		"no terminal to type it at": {
			prompt: cmdkit.Prompt{Secret: clitest.AnswersThenEnds()},
			status: 2,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := newKeyring()
			where := homeWithJira(t, onMacOS(kept))

			// Act
			_, err := clitest.RunStreamsAt(t, where, tt.prompt, "secret", "set", "jira")

			// Assert
			wantExit(t, err, tt.status)

			if kept.storedJira() {
				t.Error("the keychain was handed a value that was never read")
			}
		})
	}
}

func TestSecretSetUnderALockedKeyringKeepsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := refusing("secret-tool: Cannot create an item in a locked collection")
	where := homeWithJira(t, onLinux(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

	// Assert
	if !errors.Is(err, keychain.ErrKeychainLocked) {
		t.Errorf("secret set jira = %v, want keychain.ErrKeychainLocked", err)
	}

	if !strings.Contains(printed.Stderr, "unlock") {
		t.Errorf("stderr = %q, want it to say to unlock the keyring", printed.Stderr)
	}
}

func TestSecretSetTheKeychainRefusesSaysSoAndNeverTheToken(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := refusing("security: User interaction is not allowed. " + jiraToken)
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(jiraToken), "secret", "set", "jira")

	// Assert
	wantExit(t, err, 1)

	if !errors.Is(err, keychain.ErrNotKept) {
		t.Errorf("secret set jira = %v, want keychain.ErrNotKept", err)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, jiraToken) {
		t.Errorf("the output carried the token: %+v", printed)
	}
}

func TestSecretRemoveTheKeychainRefusesSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := refusing("security: User interaction is not allowed.")
	where := homeWithJira(t, onMacOS(kept))

	// Act
	_, err := clitest.RunStreamsAt(t, where, confirming(), "secret", "remove", "jira")

	// Assert
	wantExit(t, err, 1)

	if !errors.Is(err, keychain.ErrNotDeleted) {
		t.Errorf("secret remove jira = %v, want keychain.ErrNotDeleted", err)
	}
}

func TestSecretSetInterruptedWhileTheKeychainIsLookedForKeepsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	command, interrupt := context.WithCancel(t.Context())
	defer interrupt()

	kept := newKeyring()
	platform := onLinux(kept)
	platform.Run = func(ctx context.Context, _ proc.Command, _ []byte) ([]byte, error) {
		interrupt()

		return nil, context.Cause(ctx)
	}

	where := homeWithJira(t, platform)
	root := cli.NewRootCmdOver(clitest.UnusedPrompt(t), nil, nil, clitest.EnvironmentFor(t, where))
	root.SetArgs([]string{"secret", "set", "jira"})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})

	// Act
	err := root.ExecuteContext(command)

	// Assert
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Errorf("secret set jira = %v, want the keychain's finding cut short", err)
	}
}

func TestSecretRemoveKeepsTheItemWhenTheAnswerCannotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep(jiraItem, jiraToken)
	where := homeWithJira(t, onMacOS(kept))
	prompt := cmdkit.Prompt{Line: func(string) (string, error) { return "", errBroken }}

	// Act
	_, err := clitest.RunStreamsAt(t, where, prompt, "secret", "remove", "jira")

	// Assert
	wantExit(t, err, 1)

	if !errors.Is(err, errBroken) || kept.keptJira() != jiraToken {
		t.Errorf("secret remove jira, the answer unread = %v, keeping %q; want the read's failure, the token left",
			err, kept.keptJira())
	}
}

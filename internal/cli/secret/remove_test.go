// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/secret"
)

func TestSecretRemoveTakesTheTokenOutOfTheItem(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep(jiraItem, jiraToken)
	where := homeWithJira(t, onLinux(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "remove", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret remove jira = %v", err)
	}

	if got := kept.keptJira(); got != "" {
		t.Errorf("the Secret Service still keeps %q under %q", got, jiraItem)
	}

	if printed.Stdout != "" || !strings.Contains(printed.Stderr, jiraItem) {
		t.Errorf("printed %+v, want nothing on stdout and the item named on stderr", printed)
	}
}

func TestSecretRemoveOfNoItemSucceeds(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "remove", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret remove jira = %v", err)
	}

	if !strings.Contains(printed.Stderr, "holds no Jira token for "+jiraAt) {
		t.Errorf("stderr = %q, want a note that the keychain holds none", printed.Stderr)
	}
}

func TestSecretRemoveWithoutAKeychainIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, withoutSecretTool(kept))

	// Act
	_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "remove", "jira", jiraAt)

	// Assert
	wantExit(t, err, 4)

	if !errors.Is(err, secret.ErrNoKeychain) {
		t.Errorf("err = %v, want secret.ErrNoKeychain", err)
	}
}

func TestSecretRemoveUnderDryRunRemovesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep(jiraItem, jiraToken)
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "--dry-run", "secret", "remove", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret remove jira --dry-run = %v", err)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("a dry run left %q under %q, want the token kept", got, jiraItem)
	}

	if !strings.Contains(printed.Stderr, "dry run: would remove") {
		t.Errorf("stderr = %q, want it to say what it would remove", printed.Stderr)
	}
}

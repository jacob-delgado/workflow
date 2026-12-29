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

// forgeToken is the forge token the tests keep, which no output may carry.
const forgeToken = "forge-token-kept-6666"

func TestSecretSetForgeDefaultsToTheRemotesHost(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{
		Dir: clitest.RepoWithRemote(t, "git@GitHub.Example.com:owner/repo.git"), Home: clitest.Home(t),
		Keychain: onMacOS(kept),
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(forgeToken), "secret", "set", "forge")

	// Assert
	if got := kept.keptIn("workflow-forge github.example.com"); err != nil || got != forgeToken {
		t.Fatalf("secret set forge = %v, keeping %q for the remote's host; want the token typed (%+v)",
			err, got, printed)
	}

	if !strings.Contains(printed.Stderr, "forge token for github.example.com (from the remote origin)") ||
		strings.Contains(printed.Stdout+printed.Stderr, forgeToken) {
		t.Errorf("stderr = %q, want it to name the host and where it came from, never the token", printed.Stderr)
	}
}

func TestSecretSetForgeTakesTheHostGiven(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onLinux(kept)}

	// Act
	_, err := clitest.RunStreamsAt(t, where, typed(forgeToken), "secret", "set", "forge", "Git.Example.com:8443")

	// Assert
	if got := kept.keptIn("workflow-forge git.example.com"); err != nil || got != forgeToken {
		t.Errorf("secret set forge = %v, keeping %q; want the token kept for the host as the forge names it", err, got)
	}
}

func TestSecretSetForgeTakesTheHomeFilesHostWithNoRemote(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}
	clitest.WriteFile(t, where.Home, `{"forge": {"kind": "gitlab", "host": "gitlab.example.com"}}`)

	// Act
	_, err := clitest.RunStreamsAt(t, where, typed(forgeToken), "secret", "set", "forge")

	// Assert
	if got := kept.keptIn("workflow-forge gitlab.example.com"); err != nil || got != forgeToken {
		t.Errorf("secret set forge = %v, keeping %q; want the token kept for forge.host", err, got)
	}
}

func TestSecretSetForgeWithNoHostIsAConfigurationError(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}
	clitest.WriteFile(t, where.Home, `{}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "forge")

	// Assert
	wantExit(t, err, 3)

	if !errors.Is(err, secret.ErrNoAddress) || !strings.Contains(printed.Stderr, "workflow secret set forge <host>") {
		t.Errorf("secret set forge = %v, stderr %q; want ErrNoAddress saying how to give the host", err, printed.Stderr)
	}
}

func TestSecretRemoveForgeTakesTheTokenOutOfTheItem(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep("workflow-forge github.com", forgeToken)
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}

	// Act
	_, err := clitest.RunStreamsAt(t, where, confirming(), "secret", "remove", "forge", "github.com")

	// Assert
	if left := kept.keptIn("workflow-forge github.com"); err != nil || left != "" {
		t.Errorf("secret remove forge = %v, the item keeps %t; want it removed", err, left != "")
	}
}

func TestSecretSetForgeOfSomethingNoHostIsUsage(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "forge", "git example")

	// Assert
	wantExit(t, err, 2)

	if !strings.Contains(printed.Stderr, `not a host: "git example"`) || kept.runs() != 0 {
		t.Errorf("stderr = %q after %d runs; want the host refused before the keychain is run", printed.Stderr,
			kept.runs())
	}
}

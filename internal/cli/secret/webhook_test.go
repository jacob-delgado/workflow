// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// webhookURL is the webhook the tests keep, which no output may carry.
const webhookURL = "https://hooks.example.com/services/T0/B0/kept7777"

func TestSecretSetWebhookKeepsItForTheHomeFilesName(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}
	clitest.WriteFile(t, where.Home, `{"messaging": {"webhook": "team"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(webhookURL), "secret", "set", "webhook")

	// Assert
	if got := kept.keptIn("workflow-webhook team"); err != nil || got != webhookURL {
		t.Fatalf("secret set webhook = %v, keeping %q (%+v); want the URL typed", err, got, printed)
	}

	if !strings.Contains(printed.Stderr, "webhook URL for team (from ~/.workflow.json)") ||
		strings.Contains(printed.Stdout+printed.Stderr, webhookURL) {
		t.Errorf("stderr = %q, want it to name the webhook and where its name came from, never its URL",
			printed.Stderr)
	}
}

func TestSecretSetWebhookDefaultsToTheSectionsName(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: clitest.GithubRepo(t, "feature"), Home: clitest.Home(t), Keychain: onMacOS(kept)}
	clitest.WriteFile(t, where.Home, `{"messaging": {"webhook": "team"},`+
		` "repositories": {"github.com/owner/repo": {"messaging": {"webhook": "owners"}}}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, typed(webhookURL), "secret", "set", "webhook")

	// Assert
	if got := kept.keptIn("workflow-webhook owners"); err != nil || got != webhookURL {
		t.Errorf("secret set webhook = %v, keeping %q (%+v); want the URL kept for the section's webhook", err, got,
			printed)
	}
}

func TestSecretSetWebhookTakesTheNameGiven(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onLinux(kept)}

	// Act
	_, err := clitest.RunStreamsAt(t, where, typed(webhookURL), "secret", "set", "webhook", "releases")

	// Assert
	if got := kept.keptIn("workflow-webhook releases"); err != nil || got != webhookURL {
		t.Errorf("secret set webhook releases = %v, keeping %q; want the URL kept for the name given", err, got)
	}
}

func TestSecretSetWebhookOfABadNameIsUsage(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(kept)}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "webhook",
		strings.Repeat("w", 65))

	// Assert
	wantExit(t, err, 2)

	if !strings.Contains(printed.Stderr, "at most 64 characters") || kept.runs() != 0 {
		t.Errorf("stderr = %q after %d runs; want the name refused before the keychain is run", printed.Stderr,
			kept.runs())
	}
}

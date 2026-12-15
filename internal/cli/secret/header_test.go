// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// headerValue is the header value the tests keep, which no output may carry.
const headerValue = "gateway-value-kept-8888"

func TestSecretSetJiraHeaderUsesTheCanonicalName(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, piped(headerValue+"\n"), "secret", "set", "jira-header", "x-gateway")

	// Assert
	if got := kept.keptIn("workflow-jira-header " + jiraAt + " X-Gateway"); err != nil || got != headerValue {
		t.Fatalf("secret set jira-header = %v, keeping %q (%+v); want the value piped in, under the canonical name",
			err, got, printed)
	}

	if !strings.Contains(printed.Stderr, "jira.headers value for X-Gateway at "+jiraAt+" (from ~/.workflow.json)") ||
		strings.Contains(printed.Stdout+printed.Stderr, headerValue) {
		t.Errorf("stderr = %q, want it to name the header and Jira's address, never the value", printed.Stderr)
	}
}

func TestSecretSetJiraHeaderWithoutANameIsUsage(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira-header")

	// Assert
	wantExit(t, err, 2)

	if !strings.Contains(printed.Stderr, "workflow secret set jira-header <Name>") || kept.runs() != 0 {
		t.Errorf("stderr = %q after %d runs; want the name asked for before the keychain is run", printed.Stderr,
			kept.runs())
	}
}

func TestSecretSetJiraHeaderOfANameThatIsNoTokenIsUsage(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira-header", "X Gateway")

	// Assert
	wantExit(t, err, 2)

	if !strings.Contains(printed.Stderr, "jira.headers name") || kept.runs() != 0 {
		t.Errorf("stderr = %q after %d runs; want the name refused before the keychain is run", printed.Stderr,
			kept.runs())
	}
}

func TestSecretRemoveJiraHeaderTakesTheValueOut(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep("workflow-jira-header "+jiraAt+" X-Gateway", headerValue)
	where := homeWithJira(t, onLinux(kept))

	// Act
	_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "remove", "jira-header", "X-Gateway")

	// Assert
	if left := kept.keptIn("workflow-jira-header " + jiraAt + " X-Gateway"); err != nil || left != "" {
		t.Errorf("secret remove jira-header = %v, the item keeps %t; want it removed", err, left != "")
	}
}

func TestSecretSetJiraHeaderWithNoJiraAddressIsAConfigurationError(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: t.TempDir(), Keychain: onMacOS(kept)}
	clitest.WriteFile(t, where.Home, `{}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira-header", "X-Gateway")

	// Assert
	wantExit(t, err, 3)

	if !strings.Contains(printed.Stderr, "jira.base_url is not set") {
		t.Errorf("stderr = %q, want it to say jira.base_url is not set", printed.Stderr)
	}
}

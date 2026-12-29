// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Where a keychain keeps credentials, a Slack user token's secrets are the
// keychain item workflow-slack alone: those a file holds are never read,
// refreshed or rewritten, and each run warns of each. The Slack API's
// address is honored there only on this machine.

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// slackSecretsAtHome is a home file keeping a Slack user token's secrets
// beside the app they are for, which a keychain ignores.
const slackSecretsAtHome = `{"messaging": {"kind": "slack", "client_id": "` + clitest.SlackClientID + `",` +
	` "refresh_token": "xoxe-1-file-7777", "channel": "#dev"}}`

func TestSlackLoginUnderTheKeychainNeverWritesASecretToTheFile(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))

	security := newSecurity()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(security)}
	path := clitest.WriteFile(t, where.Home, slackSecretsAtHome)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if err != nil || !strings.Contains(security.keptIn(string(keychain.Slack)), renewedRefresh) {
		t.Fatalf("slack login = %v (%+v); want the pair Slack gave kept in the keychain", err, printed)
	}

	held, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(held), renewedRefresh) || strings.Contains(string(held), "xoxe.xoxp-1-new") {
		t.Errorf("the file holds %s (%v); want no secret Slack gave written there", held, err)
	}

	if warning := "messaging.refresh_token in ~/.workflow.json is ignored"; strings.Count(printed.Stderr, warning) != 1 {
		t.Errorf("stderr said %q; want %q once", printed.Stderr, warning)
	}
}

func TestSlackAPIOffThisMachineIsIgnoredUnderTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(newSecurity())}
	clitest.WriteFile(t, where.Home, `{"messaging": {"kind": "slack", "client_id": "`+clitest.SlackClientID+`"}}`)
	clitest.SetVariable(t, credentials.SlackAPIVariable, "https://slack-proxy.example.com")

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	warning := "$WORKFLOW_SLACK_API in the environment is ignored"
	if err != nil || strings.Count(printed.Stderr, warning) != 1 {
		t.Errorf("config show = %v, stderr %q; want %q once", err, printed.Stderr, warning)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// A login on macOS keeps the Slack user token's secrets in the keychain,
// through macOS's own security and no other: a security earlier on PATH would
// be handed every secret on its input.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

func TestSlackLoginRunsSecurityFromUsrBin(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))

	security := &securityAt{kept: map[string]string{}}
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(security)}
	clitest.WriteFile(t, where.Home, slackUserTokenFile)

	var askedLine, askedSecret []string

	prompt := asking([]string{clitest.SlackClientID}, &askedLine, &askedSecret)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, prompt, "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if err != nil || len(security.ran) == 0 || !strings.Contains(security.kept[string(keychain.Slack)], renewedRefresh) {
		t.Fatalf("slack login = %v after %d runs of security, %+v; want the pair Slack gave kept in the keychain",
			err, len(security.ran), printed)
	}

	for _, program := range security.ran {
		if program.Path != "/usr/bin/security" {
			t.Errorf("ran %s at %q, want /usr/bin/security", program.Name, program.Path)
		}
	}
}

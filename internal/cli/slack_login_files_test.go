// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// A login keeps every piece of the Slack user token in one file: the client
// ID beside the secrets, in the file the secrets are read from, so every
// directory that reads the secrets reads the app they are for too.

import (
	"path/filepath"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
)

// renewedRefresh is the refresh token slackExchanging's Slack gives back.
const renewedRefresh = "xoxe-1-next"

// homeMessaging is the messaging block of the home file alone, as a directory
// with no file of its own reads it.
func homeMessaging(t *testing.T, home string) config.Messaging {
	t.Helper()

	cfg, _, err := config.ReadFile(filepath.Join(home, config.FileName))
	if err != nil {
		t.Fatalf("reading the home file: %v", err)
	}

	return cfg.Messaging
}

func TestSlackLoginInARepositoryNamesTheAppBesideItsSecretsAtHome(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t)}
	clitest.WriteFile(t, where.Home, `{}`)
	repository := clitest.WriteFile(t, where.Dir, slackUserTokenFile)
	slackExchanging(t, func() {})
	person := browserOpening(t, 0, approving(theCode))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	held := homeMessaging(t, where.Home)
	if err != nil || held.ClientID != clitest.SlackClientID || held.RefreshToken.Reveal() != renewedRefresh {
		t.Errorf("slack login = %v (%+v); the home file names the app %q beside its refresh token %t; want the "+
			"client ID kept with the secrets", err, printed, held.ClientID, held.RefreshToken.Reveal() == renewedRefresh)
	}

	unchanged(t, repository, slackUserTokenFile)
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// A login on Linux keeps the Slack user token's secrets in the Secret Service
// where one answers, as macOS keeps them in its keychain, and in the
// configuration file where none does.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

func TestSlackLoginOnLinuxKeepsThePairInTheSecretService(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))

	service := newSecretService()
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onLinux(service)}
	homeFile := clitest.WriteFile(t, where.Home, slackUserTokenFile)

	var askedLine, askedSecret []string

	prompt := asking([]string{clitest.SlackClientID}, &askedLine, &askedSecret)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, prompt, "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	written, readErr := os.ReadFile(homeFile)
	if err != nil || readErr != nil || !strings.Contains(service.storedUnder(keychain.Slack), renewedRefresh) {
		t.Fatalf("slack login = %v (%+v), reading the file %v; want the pair Slack gave kept in the Secret Service",
			err, printed, readErr)
	}

	if strings.Contains(string(written), renewedRefresh) || !strings.Contains(string(written), clitest.SlackClientID) {
		t.Errorf("the home file holds:\n%s\nwant the app's client ID alone, no secret", written)
	}
}

func TestSlackLoginOnLinuxWithoutASecretServiceKeepsTheFile(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))

	service := &secretServiceAt{kept: map[string]string{}, refusal: noSecretService}
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onLinux(service)}
	clitest.WriteFile(t, where.Home, slackUserTokenFile)

	var askedLine, askedSecret []string

	prompt := asking([]string{clitest.SlackClientID}, &askedLine, &askedSecret)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, prompt, "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	cfg, loadErr := config.Load(t.TempDir(), where.Home)
	if err != nil || loadErr != nil || cfg.Messaging.RefreshToken.Reveal() != renewedRefresh ||
		service.stored(keychain.Slack) {
		t.Errorf("slack login = %v (%+v), loading %v; want the pair kept in %s, and nothing in the Secret Service",
			err, printed, loadErr, filepath.Join(where.Home, config.FileName))
	}
}

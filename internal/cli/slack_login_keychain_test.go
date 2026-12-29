// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// A login on macOS keeps the Slack user token's secrets in the keychain,
// through macOS's own security and no other: a security earlier on PATH would
// be handed every secret on its input.

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/slackauth"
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

func TestSlackLoginWhereTheKeychainWillNotKeepOpensNoBrowser(t *testing.T) {
	t.Parallel()

	// Arrange
	opened := browserRecording(t)
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(refusingSecurity())}
	clitest.WriteFile(t, where.Home, slackUserTokenFile)

	// Act
	_, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	if !errors.Is(err, slackauth.ErrKeepRefused) {
		t.Errorf("slack login = %v, want %v before the browser opens", err, slackauth.ErrKeepRefused)
	}

	nothingOpened(t, opened)
}

func TestSlackLoginSaysWhenTheHomeFileStopsParsingOnceThePairIsKept(t *testing.T) {
	t.Parallel()

	// Arrange
	// The keychain keeps the pair, and the home file stops parsing before
	// the login reads it back to ask Slack whose token it is.
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))
	home := clitest.Home(t)
	path := clitest.WriteFile(t, home, slackUserTokenFile)
	security := newSecurity()
	security.afterKeep = func(service string) {
		if service == string(keychain.Slack) {
			clitest.BreakFile(t, path)()
		}
	}

	where := clitest.Place{Dir: t.TempDir(), Home: home, Keychain: onMacOS(security)}

	// Act
	_, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), path) {
		t.Errorf("slack login = %v, want the home file %s named as one that does not parse", err, path)
	}
}

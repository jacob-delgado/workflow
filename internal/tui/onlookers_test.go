// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

// The footer says, once as the interface opens, who besides its services
// can see a credential here, by variable, key and host, never by value or
// login: what the directory's configuration and the environment named as
// it was wired.

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/tui"
)

// watchedBy is w's interface wired with ignored and onlookers, sized and
// with everything it loads at start loaded.
func watchedBy(t *testing.T, w *world, ignored credentials.Ignored, onlookers credentials.Onlookers) tui.Model {
	t.Helper()

	deps := w.deps()
	deps.Settings.Ignored, deps.Settings.Onlookers = ignored, onlookers
	model := sized(t, tui.New(w.cfg, nil, deps), wide, 40)

	return drain(t, model, model.Init())
}

// aProxy is a proxy every credentialed request goes through.
func aProxy() credentials.Onlooker {
	return credentials.Onlooker{
		Watch: credentials.WatchProxy, Where: credentials.WhereEnvironment,
		What: "$HTTPS_PROXY", At: "proxy.example.com:3128",
	}
}

// aReadableToken is a Jira token in the home file, which every program can
// read where there is no keychain.
func aReadableToken() credentials.Onlooker {
	return credentials.Onlooker{
		Watch: credentials.WatchReadable, Where: credentials.WhereHomeFile, What: config.KeyJiraToken,
	}
}

func TestOnlookersAreNoticedAtStart(t *testing.T) {
	t.Parallel()

	// Arrange
	escaping := credentials.Onlooker{
		Watch: credentials.WatchReadable, Where: credentials.WhereRepositoryFile, What: "jira.headers.\x1b]52;c;eA==\a",
	}

	// Act
	model := watchedBy(t, reposWorld(), nil, credentials.Onlookers{aProxy(), aReadableToken(), escaping})

	// Assert
	view := model.View().Content
	requireScreen(t, view, "3 others can see a credential here (workflow doctor lists them): "+
		"$HTTPS_PROXY, the proxy proxy.example.com:3128; jira.token in ~/.workflow.json")
	refuseScreen(t, view, "\x1b]52", "\a")
}

func TestOneOnlookerIsNoticedAsOne(t *testing.T) {
	t.Parallel()

	// Act
	model := watchedBy(t, reposWorld(), nil, credentials.Onlookers{aProxy()})

	// Assert
	requireScreen(t, model.View().Content,
		"1 other can see a credential here (workflow doctor lists them): $HTTPS_PROXY, the proxy proxy.example.com:3128")
}

func TestNoOnlookerNoticesNothing(t *testing.T) {
	t.Parallel()

	// Act
	model := watchedBy(t, reposWorld(), nil, nil)

	// Assert
	refuseScreen(t, model.View().Content, "can see a credential")
}

func TestOnlookersWaitTheirTurnBehindTheIgnoredCredentials(t *testing.T) {
	t.Parallel()

	// Act: open where both are to be said
	opening := watchedBy(t, reposWorld(), credentials.Ignored{homeToken()}, credentials.Onlookers{aProxy()})

	// Assert: the ignored credentials are said first
	requireScreen(t, opening.View().Content, "Ignoring 1 credential outside the keychain")
	refuseScreen(t, opening.View().Content, "can see a credential")

	// Act: read the pane again, which gives the notice to the one waiting
	looked := typing(t, opening, refreshKey)

	// Assert: the onlookers are said next
	requireScreen(t, looked.View().Content, "1 other can see a credential here")
}

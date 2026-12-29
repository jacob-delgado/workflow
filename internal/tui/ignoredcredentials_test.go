// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

// The footer says, once as the interface opens, which sources of a
// credential the keychain ignores here, by key and file, never by value:
// what the directory's configuration named as it was wired, so a switch
// says the new directory's and never the old one's.

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/tui"
)

// refreshKey reads the pane again: an action, which clears the footer's
// notice and gives it to one waiting, where moving about would not.
const refreshKey = "r"

// wide is a terminal wide enough to show a notice of three sources whole.
const wide = 200

// opened is w's interface wired with ignored as the sources its
// configuration names that the keychain ignores, sized and with everything
// it loads at start loaded.
func opened(t *testing.T, w *world, ignored credentials.Ignored) tui.Model {
	t.Helper()

	deps := w.deps()
	deps.Settings.Ignored = ignored
	model := sized(t, tui.New(w.cfg, nil, deps), wide, 40)

	return drain(t, model, model.Init())
}

// arrivedWith is w's interface wired with ignored, opened after next as the
// command line opens it, with everything it loads at start loaded.
func arrivedWith(t *testing.T, w *world, ignored credentials.Ignored, next tui.Next) tui.Model {
	t.Helper()

	deps := w.deps()
	deps.Settings.Ignored = ignored
	model := sized(t, tui.New(w.cfg, nil, deps), wide, 40).Arrived(next)

	return drain(t, model, model.Init())
}

// homeToken is a Jira token in the home file, a source the keychain ignores.
func homeToken() credentials.IgnoredSource {
	return credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyJiraToken}
}

// repositoryProgram is a token command in the repository's file, a source
// the keychain ignores.
func repositoryProgram() credentials.IgnoredSource {
	return credentials.IgnoredSource{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenCommand}
}

func TestIgnoredCredentialsAreNoticedAtStart(t *testing.T) {
	t.Parallel()

	// Arrange
	escaping := credentials.IgnoredSource{Where: credentials.WhereRepositoryFile, What: "jira.headers.\x1b]52;c;eA==\a"}

	// Act
	model := opened(t, reposWorld(), credentials.Ignored{homeToken(), repositoryProgram(), escaping})

	// Assert
	view := model.View().Content
	requireScreen(t, view, "Ignoring 3 credentials outside the keychain (workflow doctor lists them): "+
		"jira.token in ~/.workflow.json; jira.token_command in ~/src/api/.workflow.json")
	refuseScreen(t, view, "\x1b]52", "\a")
}

func TestOneIgnoredCredentialIsNoticedAsOne(t *testing.T) {
	t.Parallel()

	// Act
	model := opened(t, reposWorld(), credentials.Ignored{homeToken()})

	// Assert
	requireScreen(t, model.View().Content,
		"Ignoring 1 credential outside the keychain (workflow doctor lists them): jira.token in ~/.workflow.json")
}

func TestTheFooterNamesAnIgnoredConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	wiki := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyConfluenceToken}

	// Act
	model := opened(t, reposWorld(), credentials.Ignored{wiki})

	// Assert
	requireScreen(t, model.View().Content,
		"Ignoring 1 credential outside the keychain (workflow doctor lists them): confluence.token in ~/.workflow.json")
}

func TestNothingIgnoredNoticesNothing(t *testing.T) {
	t.Parallel()

	// Act
	model := opened(t, reposWorld(), nil)

	// Assert
	refuseScreen(t, model.View().Content, "Ignoring")
}

// webWorld is a world working in web's root, whose own file is read beside
// the home file.
func webWorld() *world {
	web := webPlace()
	web.Config = config.Files{Repo: webRoot + "/.workflow.json", Home: anaHome + "/.workflow.json"}
	arriving := reposWorld()
	arriving.dirs.here = web

	return arriving
}

func TestASwitchNoticesTheIgnoredCredentialsOfTheNewDirectory(t *testing.T) {
	t.Parallel()

	// Arrange
	moved := typing(t, opened(t, reposWorld(), nil), reposKey, "j", switchDirKey)
	left, _ := pressed(t, moved, keyEnter)
	arrived := arrivedWith(t, webWorld(), credentials.Ignored{repositoryProgram()}, left.Destination())

	// Act
	looked := typing(t, arrived, refreshKey)

	// Assert
	requireScreen(t, looked.View().Content,
		"Ignoring 1 credential outside the keychain (workflow doctor lists them): "+
			"jira.token_command in ~/src/web/.workflow.json")
}

func TestTheDirectoryLeftCarriesNoNoticeAcrossASwitch(t *testing.T) {
	t.Parallel()

	// Act: open where the repository's file names a token command
	working := opened(t, reposWorld(), credentials.Ignored{repositoryProgram()})

	// Assert: it is noticed there
	requireScreen(t, working.View().Content, "jira.token_command in ~/src/api/.workflow.json")

	// Act: switch to a directory whose configuration names none
	left, _ := pressed(t, typing(t, working, reposKey, "j", switchDirKey), keyEnter)
	arrived := typing(t, arrivedWith(t, webWorld(), nil, left.Destination()), refreshKey)

	// Assert: the list of the directory left is never noticed
	refuseScreen(t, arrived.View().Content, "Ignoring", "jira.token_command")
}

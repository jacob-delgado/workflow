// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// The rows of Confluence's section, after Jira's last.
const (
	confluenceBaseURLRow = markdownRow + 2
	confluenceTokenRow   = markdownRow + 3
)

// confluenceToken is the Confluence token a configuration Settings reads
// holds.
const confluenceToken = "confluence-test-token-not-real-8642"

// withConfluence is a world whose configuration names a Confluence and holds
// its token.
func withConfluence() *world {
	repo := newWorld()
	repo.settings.Confluence = config.Confluence{BaseURL: "https://wiki.example.com", Token: confluenceToken}

	return repo
}

func TestConfluenceHasASectionInSettings(t *testing.T) {
	t.Parallel()

	// Act
	view := typing(t, withConfluence().live(t, 120, 40), toRow(confluenceBaseURLRow)...).View().Content

	// Assert
	requireScreen(t, view, "Confluence", "https://wiki.example.com")
}

func TestAStoredConfluenceTokenIsShownMasked(t *testing.T) {
	t.Parallel()

	// Act
	view := typing(t, withConfluence().live(t, 120, 40), toRow(confluenceTokenRow)...).View().Content

	// Assert
	requireScreen(t, view, "****8642")
	refuseScreen(t, view, confluenceToken)
}

func TestAConfluenceTokenTypedInSettingsIsSaved(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := withConfluence()

	// Act
	typing(t, repo.live(t, 120, 40), editing(confluenceTokenRow, typedSecret)...)

	// Assert
	if token := repo.settings.Confluence.Token.Reveal(); token != typedSecret {
		t.Errorf("saved the Confluence token as %q, want the one typed", config.Redact(token))
	}
}

func TestTheConfluenceTokensHintNamesTokenEnv(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := withConfluence()
	repo.settings.Confluence.Token, repo.settings.Confluence.TokenEnv = "", "CONFLUENCE_TOKEN"

	// Act
	view := typing(t, repo.live(t, 120, 40), toRow(confluenceTokenRow)...).View().Content

	// Assert
	requireScreen(t, view, "Taken from token_env: CONFLUENCE_TOKEN")
}

func TestTheConfluenceTokensHintIsNotJiras(t *testing.T) {
	t.Parallel()

	// Arrange
	// Jira's token is taken from a command; Confluence's is set nowhere, so
	// its hint says only where one typed is kept.
	repo := newWorld()
	repo.settings.Jira.Token, repo.settings.Jira.TokenCommand = "", sourceCommand

	// Act
	view := typing(t, repo.live(t, 120, 40), toRow(confluenceTokenRow)...).View().Content

	// Assert
	requireScreen(t, view, "A personal access token, kept in your keychain for this address")
}

func TestRemovingTheConfluenceTokenSaysSo(t *testing.T) {
	t.Parallel()

	// Act
	view := typing(t, withConfluence().live(t, 120, 40), append(toRow(confluenceTokenRow), removeKey)...).View().Content

	// Assert
	requireScreen(t, view, "Remove the Confluence token")
}

func TestAConfluenceBaseURLWithALoginIsRefusedAtItsRow(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := withConfluence()

	// Act
	view := typing(t, repo.live(t, 120, 40), editing(confluenceBaseURLRow, "https://ana:pw@wiki.example.com")...)

	// Assert
	if saves := repo.asked("save-settings"); len(saves) != 0 {
		t.Errorf("saved %d times, want an address with a login refused", len(saves))
	}

	requireScreen(t, view.View().Content, "carries a username and password")
}

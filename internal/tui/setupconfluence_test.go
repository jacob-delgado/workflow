// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

// Confluence in the first run's form: its address and token asked after
// Jira's, the token checked with Confluence before it is kept, and kept as
// Jira's is.

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// Confluence's answers a first run types.
const (
	firstRunConfluence      = "https://wiki.example.com"
	firstRunConfluenceToken = "first-run-wiki-token-4242"
)

// Confluence's questions.
const (
	askedConfluence      = "Confluence's address"
	askedConfluenceToken = "Your Confluence personal access token"
)

// confluence is a Confluence that answers who the token is with the run's
// Confluence status.
func (r *firstRun) confluence(request *http.Request) (*http.Response, error) {
	r.checkedMu.Lock()
	r.confluenceChecked = append(r.confluenceChecked, request.Header.Get("Authorization"))
	r.checkedMu.Unlock()

	return &http.Response{
		StatusCode: r.confluenceStatus, Header: http.Header{"Content-Type": {"application/json"}},
		Body:    io.NopCloser(strings.NewReader(`{"type":"known","username":"ana","displayName":"Ana Example"}`)),
		Request: request,
	}, nil
}

// confluenceTyped is the keys that type Confluence's address and token, up
// to its check.
func confluenceTyped() []string {
	return []string{pasted(firstRunConfluence), keyEnter, pasted(firstRunConfluenceToken), keyEnter}
}

// toTheConfluenceToken is toTheToken, then Confluence's address and token,
// up to Confluence's check.
func toTheConfluenceToken() []string {
	return append(toTheToken(), confluenceTyped()...)
}

func TestSetUpChecksConfluencesTokenAfterJirasAndNeverShowsIt(t *testing.T) {
	t.Parallel()

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, false), toTheConfluenceToken()...)

	// Assert
	view := asked.View().Content
	requireScreen(t, view, authenticated, "Confluence "+firstRunConfluence, "authenticates as Ana Example (ana)",
		askedWebhook)
	refuseScreen(t, view, firstRunConfluenceToken)
}

func TestSetUpKeepsConfluencesTokenInTheKeychainItemForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	answered := typing(t, run.model(t, false), append(toTheConfluenceToken(), webhookTyped()...)...)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	drain(t, written, cmd)

	// Assert
	path := run.where.Path(setup.Repository)

	contents, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(contents), firstRunConfluenceToken) {
		t.Fatalf("wrote %q (%v), want no Confluence token in the file", contents, err)
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Repo: path})
	if err != nil || cfg.Confluence.BaseURL != firstRunConfluence ||
		run.kept[keychain.ConfluenceToken(firstRunConfluence)] != firstRunConfluenceToken {
		t.Errorf("wrote %+v (%v), want Confluence's address, its token in its keychain item",
			cfg.Redacted().Confluence, err)
	}
}

func TestSetUpAsksWhatToDoWhenConfluenceRefusesTheToken(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.confluenceStatus = http.StatusUnauthorized

	// Act
	asked := typing(t, run.model(t, false), toTheConfluenceToken()...)

	// Assert
	requireScreen(t, asked.View().Content, "The Confluence check did not pass", "Type the token again",
		"Keep them anyway", "Leave Confluence out")
}

func TestSetUpLeavesConfluenceOutWhenAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.confluenceStatus = http.StatusUnauthorized

	keys := append(toTheConfluenceToken(), "down", "down", keyEnter, keyEnter)
	answered := typing(t, run.model(t, false), keys...)

	// Act
	written, cmd := pressed(t, answered, keyEnter)
	drain(t, written, cmd)

	// Assert
	cfg, _, err := config.LoadLayersAt(config.Files{Repo: run.where.Path(setup.Repository)})
	if err != nil || cfg.Confluence.Configured() || len(run.kept) != 1 {
		t.Errorf("wrote %+v (%v), keychain %d items; want Confluence left out, Jira's token alone kept",
			cfg.Redacted().Confluence, err, len(run.kept))
	}
}

func TestSetUpChecksOnlyTheConfluenceTokenTypedAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	const retyped = "retyped-wiki-token-1717"

	run := newFirstRun(t, http.StatusOK)
	run.confluenceStatus = http.StatusUnauthorized
	refused := typing(t, run.model(t, false), toTheConfluenceToken()...)

	// Act
	typing(t, refused, keyEnter, pasted(retyped), keyEnter)

	// Assert
	run.checkedMu.Lock()
	defer run.checkedMu.Unlock()

	if len(run.confluenceChecked) != 2 || run.confluenceChecked[1] != "Bearer "+retyped {
		t.Errorf("Confluence was asked %d times, the last with %d characters of token; want twice, the second "+
			"with only the %d typed again", len(run.confluenceChecked),
			len(strings.TrimPrefix(run.confluenceChecked[len(run.confluenceChecked)-1], "Bearer ")), len(retyped))
	}
}

func TestSetUpGoesBackFromTheWebhookToConfluencesToken(t *testing.T) {
	t.Parallel()

	// Arrange
	atWebhook := typing(t, newFirstRun(t, http.StatusOK).model(t, false), toTheConfluenceToken()...)

	// Act
	back := typing(t, atWebhook, keyEsc)

	// Assert
	requireScreen(t, back.View().Content, askedConfluenceToken)
}

func TestSetUpGoesBackFromConfluenceToJirasToken(t *testing.T) {
	t.Parallel()

	// Arrange
	atConfluence := typing(t, newFirstRun(t, http.StatusOK).model(t, false), toTheToken()...)

	// Act
	back := typing(t, atConfluence, keyEsc)

	// Assert
	requireScreen(t, back.View().Content, askedToken)
}

func TestSetUpsLastLookSaysWhereConfluencesTokenGoesWithJiraLeftOut(t *testing.T) {
	t.Parallel()

	// Arrange
	keys := append(append([]string{keyEnter, keyEnter, keyEnter}, confluenceTyped()...), keyEnter)

	// Act
	asked := typing(t, newFirstRun(t, http.StatusOK).model(t, false), keys...)

	// Assert
	requireScreen(t, asked.View().Content, "Jira       (skipped)", "Confluence "+firstRunConfluence,
		"Token      in your keychain")
}

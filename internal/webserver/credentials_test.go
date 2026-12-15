// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// ignoringDeps are deps for a Mac whose home file and repository's file
// each name a source of the Jira token the keychain ignores, the home at
// /home/ana and the repository under it.
func ignoringDeps() webserver.Deps {
	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreMacOSKeychain
	deps.Repositories.Home = "/home/ana"
	deps.Repositories.Here.Config = config.Files{
		Home: "/home/ana/.workflow.json", Repo: "/home/ana/src/api/.workflow.json",
	}
	deps.Settings.Ignored = credentials.Ignored{
		{Where: credentials.WhereHomeFile, What: config.KeyJiraToken},
		{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenEnv},
	}

	return deps
}

// shownIgnored is each ignored credential a frame carries, in a line.
// homeJiraToken is a Jira token the home file holds, as shownIgnored shows
// it.
const homeJiraToken = "home_file ~/.workflow.json jira.token"

func shownIgnored(frame api.Credentials) []string {
	shown := make([]string, 0, len(frame.Ignored))
	for _, source := range frame.Ignored {
		file := "(no file)"
		if source.File != nil {
			file = *source.File
		}

		shown = append(shown, fmt.Sprintf("%s %s %s", source.Where, file, source.What))
	}

	return shown
}

func TestSnapshotCarriesTheIgnoredCredentials(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, ignoringDeps(), config.Default())

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	got := webtest.FirstSnapshot(t, recorder.Body.String()).Credentials
	want := []string{homeJiraToken, "repository_file ~/src/api/.workflow.json jira.token_env"}

	if got.Store == nil || *got.Store != api.CredentialStoreKeychain || !reflect.DeepEqual(shownIgnored(got), want) {
		t.Errorf("credentials = %v, %q; want keychain, %q", got.Store, shownIgnored(got), want)
	}
}

func TestEachIgnoredCredentialSaysWhatToDoAboutIt(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, ignoringDeps(), config.Default())

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	fix := "Keep it with `workflow secret set jira`, then remove it from there."
	got := webtest.FirstSnapshot(t, recorder.Body.String()).Credentials

	fixes := make([]string, 0, len(got.Ignored))
	for _, source := range got.Ignored {
		fixes = append(fixes, source.Fix)
	}

	if want := []string{fix, fix}; !reflect.DeepEqual(fixes, want) {
		t.Errorf("fixes = %q, want %q", fixes, want)
	}
}

func TestSnapshotUnderNoKeychainSaysFilesAndIgnoresNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, webtest.FilledDeps(), config.Default())

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	body := recorder.Body.String()
	got := webtest.FirstSnapshot(t, body).Credentials

	if got.Store == nil || *got.Store != api.CredentialStoreFiles || got.Ignored == nil || len(got.Ignored) != 0 {
		t.Errorf("credentials = %v, %v; want files and an empty list\n%s", got.Store, got.Ignored, body)
	}
}

func TestSnapshotWhereNoKeychainWasLookedForSaysNoStore(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreUnknown
	world := webserver.World{Deps: deps, Config: config.Default()}
	handler := webtest.ServeWorld(t, world, nil)

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	if got := webtest.FirstSnapshot(t, recorder.Body.String()).Credentials; got.Store != nil {
		t.Errorf("credentials.store = %v, want none where no keychain was looked for", *got.Store)
	}
}

// handEditedToken is a Jira token a hand edit writes into the home file
// while the server runs.
const handEditedToken = "hand-edited-token-4444"

func TestAHandEditTakenUpListsTheSourcesItNames(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()
	path := filepath.Join(home, config.FileName)
	webtest.Rewrite(t, path, `{"jira": {"base_url": "https://jira.example.com"}}`)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the served file: %v", err)
	}

	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreMacOSKeychain
	deps.Repositories.Home = home
	deps.Repositories.Here.Config = config.Files{Home: path}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})
	webtest.Rewrite(t, path, `{"jira": {"base_url": "https://jira.example.com", "token": "`+handEditedToken+`"}}`)

	// Act
	body := webtest.StreamOnce(t, handler, "/api/events").Body.String()

	// Assert
	got := shownIgnored(webtest.FirstSnapshot(t, body).Credentials)
	if want := []string{homeJiraToken}; !reflect.DeepEqual(got, want) {
		t.Errorf("credentials.ignored = %q after the hand edit; want %q", got, want)
	}

	if strings.Contains(body, handEditedToken) {
		t.Errorf("the frame carries the token the hand edit wrote:\n%s", body)
	}
}

func TestAHandEditTakenUpKeepsTheEnvironmentsSources(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()
	path := filepath.Join(home, config.FileName)
	webtest.Rewrite(t, path, `{"jira": {"base_url": "https://jira.example.com"}}`)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the served file: %v", err)
	}

	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreMacOSKeychain
	deps.Repositories.Home = home
	deps.Repositories.Here.Config = config.Files{Home: path}
	deps.Settings.Ignored = credentials.Ignored{
		{Where: credentials.WhereEnvironment, What: "$" + credentials.SlackAPIVariable},
	}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})
	webtest.Rewrite(t, path, `{"jira": {"base_url": "https://jira.example.com", "token": "`+handEditedToken+`"}}`)

	// Act
	body := webtest.StreamOnce(t, handler, "/api/events").Body.String()

	// Assert
	got := shownIgnored(webtest.FirstSnapshot(t, body).Credentials)
	if want := []string{
		homeJiraToken, "environment (no file) $WORKFLOW_SLACK_API",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("credentials.ignored = %q after the hand edit; want %q", got, want)
	}
}

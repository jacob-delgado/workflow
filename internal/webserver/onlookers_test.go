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

// theProxy is a proxy every credentialed request goes through, by its host.
func theProxy() credentials.Onlooker {
	return credentials.Onlooker{
		Watch: credentials.WatchProxy, Where: credentials.WhereEnvironment,
		What: "$HTTPS_PROXY", At: "proxy.example.com:3128",
	}
}

// watchedDeps are deps for a machine with no keychain, the home at
// /home/ana, behind a proxy, whose home file holds a Jira token.
func watchedDeps() webserver.Deps {
	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreFiles
	deps.Repositories.Home = anaHome
	deps.Repositories.Here.Config = config.Files{Home: anaHome + "/" + config.FileName}
	deps.Settings.Onlookers = credentials.Onlookers{
		theProxy(), {Watch: credentials.WatchReadable, Where: credentials.WhereHomeFile, What: config.KeyJiraToken},
	}

	return deps
}

// shownOnlookers is each onlooker a frame carries, in a line.
func shownOnlookers(frame api.Credentials) []string {
	shown := make([]string, 0, len(frame.Onlookers))
	for _, onlooker := range frame.Onlookers {
		file, place := "(no file)", "(at nothing)"
		if onlooker.File != nil {
			file = *onlooker.File
		}

		if onlooker.At != nil {
			place = *onlooker.At
		}

		shown = append(shown, fmt.Sprintf("%s %s %s %s %s", onlooker.Watch, onlooker.Where, file, onlooker.What, place))
	}

	return shown
}

// readableHomeToken is a Jira token the home file holds, as shownOnlookers
// shows it.
const readableHomeToken = "readable home_file ~/.workflow.json jira.token (at nothing)"

// shownProxy is theProxy as shownOnlookers shows it.
const shownProxy = "proxy environment (no file) $HTTPS_PROXY proxy.example.com:3128"

func TestSnapshotCarriesTheOnlookers(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, watchedDeps(), config.Default())

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	got := webtest.FirstSnapshot(t, recorder.Body.String()).Credentials
	if want := []string{shownProxy, readableHomeToken}; !reflect.DeepEqual(shownOnlookers(got), want) {
		t.Errorf("credentials.onlookers = %q, want %q", shownOnlookers(got), want)
	}
}

func TestEachOnlookerSaysWhatItSeesAndWhatToDo(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, watchedDeps(), config.Default())

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	got := webtest.FirstSnapshot(t, recorder.Body.String()).Credentials
	files := config.Files{Home: anaHome + "/" + config.FileName}
	wired := watchedDeps().Settings.Onlookers

	if len(got.Onlookers) != len(wired) {
		t.Fatalf("credentials.onlookers = %q, want %d", shownOnlookers(got), len(wired))
	}

	for index, onlooker := range wired {
		said := got.Onlookers[index]
		if seen := onlooker.Seen(files, anaHome); said.Seen != seen || said.Fix != onlooker.Fix() {
			t.Errorf("onlooker %d says %q, %q; want %q, %q", index, said.Seen, said.Fix, seen, onlooker.Fix())
		}
	}
}

func TestSnapshotWithNoOnlookerCarriesAnEmptyList(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, webtest.FilledDeps(), config.Default())

	// Act
	recorder := webtest.StreamOnce(t, handler, "/api/events")

	// Assert
	body := recorder.Body.String()
	if got := webtest.FirstSnapshot(t, body).Credentials; got.Onlookers == nil || len(got.Onlookers) != 0 {
		t.Errorf("credentials.onlookers = %v, want an empty list\n%s", got.Onlookers, body)
	}
}

// servedAfterEdit serves the home file at a fresh home holding before, on
// a machine with no keychain whose environment sets variables, then has a
// hand edit write after over it; it answers the first frame's body.
func servedAfterEdit(t *testing.T, before, after string, variables map[string]string) string {
	t.Helper()

	home := t.TempDir()
	path := filepath.Join(home, config.FileName)
	webtest.Rewrite(t, path, before)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the served file: %v", err)
	}

	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreFiles
	deps.Repositories.Home = home
	deps.Repositories.Here.Config = config.Files{Home: path}
	deps.Settings.Lookout = credentials.Lookout{
		Store: config.CredentialStoreFiles, GOOS: "linux",
		Getenv: func(name string) string { return variables[name] },
	}
	deps.Settings.Onlookers = deps.Settings.Lookout.Onlookers(cfg)
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})
	webtest.Rewrite(t, path, after)

	return webtest.StreamOnce(t, handler, "/api/events").Body.String()
}

func TestAHandEditTakenUpListsTheCredentialsItLeavesReadable(t *testing.T) {
	t.Parallel()

	// Act
	body := servedAfterEdit(t, `{"jira": {"base_url": "https://jira.example.com"}}`,
		`{"jira": {"base_url": "https://jira.example.com", "token": "`+handEditedToken+`"}}`,
		map[string]string{"HTTPS_PROXY": "http://proxy.example.com:3128"})

	// Assert
	got := shownOnlookers(webtest.FirstSnapshot(t, body).Credentials)
	if want := []string{shownProxy, readableHomeToken}; !reflect.DeepEqual(got, want) {
		t.Errorf("credentials.onlookers = %q after the hand edit; want %q", got, want)
	}

	if strings.Contains(body, handEditedToken) {
		t.Errorf("the frame carries the token the hand edit wrote:\n%s", body)
	}
}

func TestAHandEditNamingAnotherTokenVariableListsThatOne(t *testing.T) {
	t.Parallel()

	// Act
	body := servedAfterEdit(t, `{"jira": {"base_url": "https://jira.example.com", "token_env": "OLD_PAT"}}`,
		`{"jira": {"base_url": "https://jira.example.com", "token_env": "NEW_PAT"}}`,
		map[string]string{"OLD_PAT": "old-variable-token", "NEW_PAT": "new-variable-token"})

	// Assert
	got := shownOnlookers(webtest.FirstSnapshot(t, body).Credentials)
	if want := []string{"readable environment (no file) $NEW_PAT (at nothing)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("credentials.onlookers = %q after token_env was edited; want %q", got, want)
	}
}

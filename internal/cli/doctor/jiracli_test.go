// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

// With no Jira token of workflow's own, doctor --online asks Jira with the
// one jira-cli keeps for the same Jira, names where it came from, and never
// shows it: not on either stream, in the request log, or in the store.

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// jiraCLIToken is the token jira-cli keeps, wherever it keeps it.
const jiraCLIToken = "jira-cli-doctor-token-8181"

// jiraAccepting is a Jira that answers myself for a request carrying
// authorization alone, recording that one did.
func jiraAccepting(t *testing.T, authorization string, accepted *atomic.Bool) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != authorization {
			writer.WriteHeader(http.StatusUnauthorized)

			return
		}

		accepted.Store(true)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(clitest.JiraFixture))
	}))
	t.Cleanup(server.Close)

	return server.URL
}

// jiraCLIHome is a home whose file points Jira at jiraURL and whose jira-cli
// configuration signs in to server as jdoe, sending its token as Bearer.
func jiraCLIHome(t *testing.T, jiraURL, server string) string {
	t.Helper()

	home := t.TempDir()
	clitest.WriteFile(t, home, `{"jira": {"base_url": "`+jiraURL+`"}, `+clitest.SlackWebhook+`}`)

	dir := filepath.Join(home, ".config", ".jira")

	err := os.MkdirAll(dir, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(dir, ".config.yml"),
		[]byte("server: "+server+"\nlogin: jdoe\nauth_type: bearer\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return home
}

// keyringKeepingJiraCLIs is a Secret Service that keeps jira-cli's token for
// jdoe, as go-keyring keeps it, and no item of workflow's.
func keyringKeepingJiraCLIs() keychain.Platform {
	var stored string

	run := func(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
		switch {
		case program.Args[0] == store:
			stored = string(input)
		case program.Args[0] == lookup && slices.Contains(program.Args, "workflow-probe"):
			return []byte(stored), nil
		case program.Args[0] == lookup && strings.Join(program.Args, " ") == "lookup -- service jira-cli username jdoe":
			return []byte(jiraCLIToken), nil
		case program.Args[0] == lookup:
			return nil, &proc.ExitError{Program: program.Name, Code: 1}
		}

		return nil, nil
	}

	return linuxWith(run, true)
}

// shownAnywhere reports whether jira-cli's token is in what a run printed, or
// in any file under the directories named.
func shownAnywhere(t *testing.T, printed clitest.Streams, dirs ...string) bool {
	t.Helper()

	shown := strings.Contains(printed.Stdout+printed.Stderr, jiraCLIToken)

	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.Type().IsRegular() {
				contents, _ := os.ReadFile(path)
				shown = shown || strings.Contains(string(contents), jiraCLIToken)
			}

			return nil
		})
	}

	return shown
}

func TestDoctorOnlineAsksJiraWithJiraCLIsKeyringItem(t *testing.T) {
	t.Parallel()

	// Arrange
	var accepted atomic.Bool

	jiraURL := jiraAccepting(t, "Bearer "+jiraCLIToken, &accepted)
	home := jiraCLIHome(t, jiraURL, jiraURL)
	state := t.TempDir()
	requests := filepath.Join(state, "requests.log")
	where := clitest.Place{Dir: home, Home: home, State: state, Keychain: keyringKeepingJiraCLIs()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "--request-log", requests, "doctor", "--online")

	// Assert
	if row := credentialRow(printed.Stdout, "jira"); !accepted.Load() ||
		row != "authenticates as Fred F. User (fred) (token from jira-cli's keyring item)" {
		t.Errorf("doctor's jira row = %q, Jira accepted %t; want jira-cli's token sent:\n%s",
			row, accepted.Load(), printed.Stdout)
	}

	if shownAnywhere(t, printed, state) {
		t.Errorf("jira-cli's token was shown or kept:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorOnlineWithNoKeychainAsksJiraWithJiraCLIsVariable(t *testing.T) {
	t.Parallel()

	// Arrange
	var accepted atomic.Bool

	jiraURL := jiraAccepting(t, "Bearer "+jiraCLIToken, &accepted)
	home := jiraCLIHome(t, jiraURL, jiraURL)
	clitest.SetVariable(t, "JIRA_API_TOKEN", jiraCLIToken)
	state := t.TempDir()

	// Act
	printed, _ := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home, State: state},
		clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	want := "authenticates as Fred F. User (fred) (token from jira-cli's JIRA_API_TOKEN environment variable)"
	if row := credentialRow(printed.Stdout, "jira"); !accepted.Load() || row != want {
		t.Errorf("doctor's jira row = %q, Jira accepted %t; want %q:\n%s", row, accepted.Load(), want, printed.Stdout)
	}

	if shownAnywhere(t, printed, state) {
		t.Errorf("jira-cli's token was shown or kept:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorOnlineSaysWhyJiraCLIsTokenIsNotSentToAnotherJira(t *testing.T) {
	t.Parallel()

	// Arrange
	var accepted atomic.Bool

	jiraURL := jiraAccepting(t, "Bearer "+jiraCLIToken, &accepted)
	home := jiraCLIHome(t, jiraURL, "https://jira.other.example")
	clitest.SetVariable(t, "JIRA_API_TOKEN", jiraCLIToken)

	// Act
	printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home},
		clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	want := "jira-cli's token is not used: jira-cli signs in to another Jira than jira.base_url"
	if row := credentialRow(printed.Stdout, "jira"); err == nil || accepted.Load() || !strings.Contains(row, want) {
		t.Errorf("doctor's jira row = %q (%v), Jira accepted %t; want it missing, saying %q:\n%s",
			row, err, accepted.Load(), want, printed.Stdout)
	}

	if shownAnywhere(t, printed) {
		t.Errorf("jira-cli's token was shown:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorUnderTheKeychainWarnsThatJiraCLIsVariableIsIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	home := jiraCLIHome(t, clitest.WorkingJira(t), "https://jira.other.example")
	clitest.SetVariable(t, "JIRA_API_TOKEN", jiraCLIToken)

	// Act
	printed, _ := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home, Keychain: keyringKeepingJiraCLIs()},
		clitest.UnusedPrompt(t), "doctor")

	// Assert
	ignored := strings.Fields(printed.Stdout)

	want := strings.Fields("$JIRA_API_TOKEN in the environment Keep it with `workflow secret set jira`, then unset it.")
	if !strings.Contains(strings.Join(ignored, " "), strings.Join(want, " ")) {
		t.Errorf("doctor does not list $JIRA_API_TOKEN as ignored, with how to keep it:\n%s", printed.Stdout)
	}

	if shownAnywhere(t, printed) {
		t.Errorf("jira-cli's token was shown:\n%s", printed.Stdout+printed.Stderr)
	}
}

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
// jira-cli's token as Bearer alone, recording that one did.
func jiraAccepting(t *testing.T, accepted *atomic.Bool) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer "+jiraCLIToken {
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

	return jiraCLIHomeSending(t, jiraURL, server, "bearer")
}

// jiraCLIHomeSending is jiraCLIHome with jira-cli sending its token by
// authType.
func jiraCLIHomeSending(t *testing.T, jiraURL, server, authType string) string {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "`+jiraURL+`"}, `+clitest.SlackWebhook+`}`)

	dir := filepath.Join(home, ".config", ".jira")

	err := os.MkdirAll(dir, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(dir, ".config.yml"),
		[]byte("server: "+server+"\nlogin: jdoe\nauth_type: "+authType+"\n"), 0o600)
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

	jiraURL := jiraAccepting(t, &accepted)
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

	jiraURL := jiraAccepting(t, &accepted)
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

func TestDoctorOnlineFindsNothingMissingWhereJiraCLIsTokenIsSent(t *testing.T) {
	t.Parallel()

	// Arrange
	var accepted atomic.Bool

	jiraURL := jiraAccepting(t, &accepted)
	home := jiraCLIHome(t, jiraURL, jiraURL)
	clitest.SetVariable(t, "JIRA_API_TOKEN", jiraCLIToken)

	// Act
	printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home},
		clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	if jira := fieldValue(printed.Stdout, "Jira"); err != nil || !accepted.Load() || jira != jiraURL+" (bearer token)" ||
		strings.Contains(printed.Stdout, "jira.token") {
		t.Errorf("doctor --online = %v, Jira %q, accepted %t; want jira-cli's Bearer token, nothing missing:\n%s",
			err, jira, accepted.Load(), printed.Stdout)
	}
}

func TestDoctorWithNoKeychainFindsNothingMissingWhereJiraCLIsTokenWouldBeSent(t *testing.T) {
	t.Parallel()

	// Arrange
	jiraURL := clitest.WorkingJira(t)
	home := jiraCLIHomeSending(t, jiraURL, jiraURL, "basic")
	clitest.SetVariable(t, "JIRA_API_TOKEN", jiraCLIToken)

	// Act
	printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home}, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if jira := fieldValue(printed.Stdout, "Jira"); err != nil || !strings.HasSuffix(jira, " (basic auth)") ||
		strings.Contains(printed.Stdout, "jira.token") {
		t.Errorf("doctor = %v, Jira %q; want jira-cli's token by HTTP Basic, nothing missing:\n%s", err, jira, printed.Stdout)
	}

	if shownAnywhere(t, printed) {
		t.Errorf("jira-cli's token was shown:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorJSONOnlineNamesTheSignInJiraCLIsKeyringItemIsSentBy(t *testing.T) {
	t.Parallel()

	// Arrange
	jiraURL := clitest.WorkingJira(t)
	home := jiraCLIHomeSending(t, jiraURL, jiraURL, "basic")
	where := clitest.Place{Dir: home, Home: home, Keychain: keyringKeepingJiraCLIs()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--json", "--online")

	// Assert
	configuration, _ := decodeReport(t, printed.Stdout)["configuration"].(map[string]any)
	if mode := configuration["jira_auth_mode"]; mode != "basic auth" {
		t.Errorf("jira_auth_mode = %v, want basic auth, as jira-cli's token is sent:\n%s", mode, printed.Stdout)
	}
}

func TestDoctorOnlineSaysWhyJiraCLIsTokenIsNotSentToAnotherJira(t *testing.T) {
	t.Parallel()

	// Arrange
	var accepted atomic.Bool

	jiraURL := jiraAccepting(t, &accepted)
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

func TestDoctorJSONOnlineNamesJiraCLIsKeyringItemAsTheSource(t *testing.T) {
	t.Parallel()

	// Arrange
	var accepted atomic.Bool

	jiraURL := jiraAccepting(t, &accepted)
	home := jiraCLIHome(t, jiraURL, jiraURL)
	where := clitest.Place{Dir: home, Home: home, Keychain: keyringKeepingJiraCLIs()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--json", "--online")

	// Assert
	result := credentialResultIn(decodeReport(t, printed.Stdout), jiraService)
	if !accepted.Load() || result["source"] != "jira_cli_keyring" {
		t.Errorf("Jira's result = %v, Jira accepted %t; want its source jira_cli_keyring", result, accepted.Load())
	}

	if shownAnywhere(t, printed) {
		t.Errorf("jira-cli's token was shown:\n%s", printed.Stdout)
	}
}

func TestDoctorJSONOnlineNamesEachJiraTokenSource(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		jira       string
		variable   string
		wantSource string
	}{
		"the file":           {jira: `"token": "jira-token-for-tests"`, wantSource: "file"},
		"a variable":         {jira: `"token_env": "WORKFLOW_JIRA"`, variable: "WORKFLOW_JIRA", wantSource: "variable"},
		"a program":          {jira: `"token_command": "echo jira-token-for-tests"`, wantSource: "program"},
		"none, nor jira-cli": {wantSource: "none"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			home := clitest.Home(t)
			jiraURL := clitest.WorkingJira(t)
			settings := `"base_url": "` + jiraURL + `"`

			if tt.jira != "" {
				settings += ", " + tt.jira
			}

			clitest.WriteFile(t, home, `{"jira": {`+settings+`}, `+clitest.SlackWebhook+`}`)

			if tt.variable != "" {
				clitest.SetVariable(t, tt.variable, "jira-token-for-tests")
			}

			// Act
			printed, _ := clitest.RunStreamsAt(t, clitest.Place{Dir: home, Home: home}, clitest.UnusedPrompt(t),
				"doctor", "--json", "--online")

			// Assert
			if source := credentialResultIn(decodeReport(t, printed.Stdout), jiraService)["source"]; source != tt.wantSource {
				t.Errorf("Jira's source = %v, want %s:\n%s", source, tt.wantSource, printed.Stdout)
			}
		})
	}
}

func TestDoctorJSONOnlineNamesNoSourceBesideAnotherService(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteConfigFor(t, clitest.Home(t), clitest.WorkingJira(t))

	// Act
	output, _ := clitest.Run(t, dir, "doctor", "--json", "--online")

	// Assert
	if source, said := credentialResultIn(decodeReport(t, output), messagingService)["source"]; said {
		t.Errorf("the messaging result names source %v, want none: source is Jira's alone:\n%s", source, output)
	}
}

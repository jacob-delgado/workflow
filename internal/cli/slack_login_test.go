// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// `workflow slack login`: what it asks, what it refuses before asking
// anything, and what it keeps once a person has authorized the app in the
// browser (browserOpening) and Slack, here a fake on this machine
// (clitest.FakeSlack), has exchanged the code for the user token.

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/slackauth"
)

// slackUserTokenFile is a configuration set up to post to Slack with a user
// token not yet logged in, keeping its credentials in the file.
const slackUserTokenFile = `{"messaging": {"kind": "slack", "channel": "#dev"}}`

// slackAppFile is slackUserTokenFile with the app clitest.SlackClientID named.
const slackAppFile = `{"messaging": {"kind": "slack", "client_id": "` + clitest.SlackClientID + `",` +
	` "channel": "#dev"}}`

// theCode is the code Slack sends the browser back with.
const theCode = "slack-code-5555"

// slackLoginArgs is the command line of a login.
func slackLoginArgs() []string {
	return []string{"slack", "login"}
}

// asking is a prompt that answers lines from lines, and every secret it is
// asked for blank, keeping which questions were asked of each.
func asking(lines []string, askedLine, askedSecret *[]string) cmdkit.Prompt {
	var secrets []string

	answer := func(answers *[]string, asked *[]string) func(string) (string, error) {
		return func(question string) (string, error) {
			*asked = append(*asked, question)

			if len(*answers) == 0 {
				return "", nil
			}

			next := (*answers)[0]
			*answers = (*answers)[1:]

			return next, nil
		}
	}

	return cmdkit.Prompt{Line: answer(&lines, askedLine), Secret: answer(&secrets, askedSecret)}
}

// loginTyped is a prompt typing a login for the app clitest.SlackClientID.
func loginTyped() cmdkit.Prompt {
	return asking([]string{clitest.SlackClientID}, new([]string), new([]string))
}

func TestSlackLoginAsksForTheClientIDOnScreenAndNothingOffIt(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), slackUserTokenFile)

	var askedLine, askedSecret []string

	// Act
	_, err := clitest.RunGuided(t, dir, asking([]string{clitest.SlackClientID}, &askedLine, &askedSecret),
		"slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if err != nil || len(askedLine) != 1 || !strings.Contains(askedLine[0], "client ID") || len(askedSecret) != 0 {
		t.Errorf("slack login = %v, asking %q on screen and %q off it; want the client ID asked on screen alone",
			err, askedLine, askedSecret)
	}
}

func TestSlackLoginOffersTheClientIDTheFileNames(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	var askedLine []string

	// Act
	_, err := clitest.RunGuided(t, dir, asking(nil, &askedLine, new([]string)), "slack", "login")

	// Assert
	browsed := awaitBrowsed(t, person)

	if err != nil || len(askedLine) != 1 || !strings.Contains(askedLine[0], clitest.SlackClientID) ||
		browsed.authorize.Get("client_id") != clitest.SlackClientID {
		t.Errorf("slack login = %v, asking %q, authorizing %q; want the file's client ID offered and taken",
			err, askedLine, browsed.authorize.Get("client_id"))
	}

	if held := homeMessaging(t, filepath.Dir(path)); held.ClientID != clitest.SlackClientID {
		t.Errorf("the file names the app %q, want %q", held.ClientID, clitest.SlackClientID)
	}
}

func TestSlackLoginStopsAtAnEmptyClientIDBeforeTheBrowser(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackUserTokenFile)
	opened := browserRecording(t)

	// Act
	_, err := clitest.RunGuided(t, dir, asking(nil, new([]string), new([]string)), "slack", "login")

	// Assert
	wantExit(t, err, 2)
	unchanged(t, path, slackUserTokenFile)
	nothingOpened(t, opened)
}

func TestSlackLoginRefusesASlackPostingThroughAWebhook(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	contents := `{"messaging": {"kind": "slack", "webhook_url": "https://hooks.slack.example/services/not-real"}}`
	path := clitest.WriteFile(t, clitest.Home(t), contents)

	// Act
	_, err := clitest.Run(t, dir, "slack", "login")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "webhook_url") {
		t.Errorf("slack login = %v, want the webhook named as what to remove first", err)
	}

	unchanged(t, path, contents)
}

func TestSlackLoginRefusesASlackPostingThroughAKeptWebhook(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	contents := `{"messaging": {"kind": "slack", "webhook": "slack", "channel": "#dev"}}`
	path := clitest.WriteFile(t, clitest.Home(t), contents)

	// Act
	_, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "slack", "login")

	// Assert
	keyed := err != nil && strings.Contains(strings.ReplaceAll(err.Error(), "webhook_url", ""), "messaging.webhook")
	if !keyed || cli.ExitStatus(err) != 3 {
		t.Errorf("slack login = %v (exit %d), want a configuration error naming messaging.webhook as what to "+
			"remove first", err, cli.ExitStatus(err))
	}

	unchanged(t, path, contents)
}

func TestSlackLoginUnderDryRunAsksAndOpensNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackUserTokenFile)
	opened := browserRecording(t)

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "slack", "login", "--dry-run")

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, "dry run") || !strings.Contains(printed.Stderr, "browser") ||
		printed.Stdout != "" {
		t.Errorf("slack login --dry-run = %v, want it to say on stderr alone that it would log in through the "+
			"browser:\n%+v", err, printed)
	}

	unchanged(t, path, slackUserTokenFile)
	nothingOpened(t, opened)
}

func TestSlackLoginNeedsAConfigurationFile(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	// Act
	_, err := clitest.Run(t, dir, "slack", "login")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "config init") {
		t.Errorf("slack login = %v, want it to send the reader to config init first", err)
	}

	_, statErr := os.Stat(filepath.Join(dir, config.FileName))
	if statErr == nil {
		t.Error("slack login wrote a configuration file")
	}
}

func TestSlackLoginKeepsWhatSlackGivesBackAndSaysWhoseItIs(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))

	dir := t.TempDir()
	// The test's world has no keychain, so the file keeps the token, never
	// the keychain of the machine the test runs on.
	path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	printed, err := clitest.RunStreams(t, dir, loginTyped(), "slack", "login")

	// Assert
	browsed := awaitBrowsed(t, person)

	if err != nil || !strings.Contains(printed.Stderr, "Logged in to Slack as ana in Acme.") || printed.Stdout != "" {
		t.Fatalf("slack login = %v, want it to say on stderr alone whose the token is:\n%+v", err, printed)
	}

	held, err := os.ReadFile(path)
	if kept := string(held); err != nil || !strings.Contains(kept, "xoxe.xoxp-1-new") ||
		!strings.Contains(kept, renewedRefresh) || strings.Contains(kept, "client_secret") {
		t.Errorf("%s holds %s (%v), want the pair Slack gave, and no client secret", path, kept, err)
	}

	if browsed.back.status != http.StatusOK || !strings.Contains(browsed.back.page, "Go back to the terminal") {
		t.Errorf("the browser came back to %d %q, want the page that sends the person back to the terminal",
			browsed.back.status, browsed.back.page)
	}
}

// unchanged fails the test when the file at path no longer holds contents.
func unchanged(t *testing.T, path, contents string) {
	t.Helper()

	held, err := os.ReadFile(path)
	if err != nil || string(held) != contents {
		t.Errorf("%s now holds %q (%v), want it left as it was", path, held, err)
	}
}

func TestSlackLoginRefusalsExitInTheirFamily(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		contents string
		prompt   func(t *testing.T) cmdkit.Prompt
		want     int
	}{
		"no configuration file": {want: 3, prompt: clitest.UnusedPrompt},
		"slack over a webhook": {
			contents: `{"messaging": {"kind": "slack", "webhook_url": "https://hooks.slack.example/services/not-real"}}`,
			want:     3, prompt: clitest.UnusedPrompt,
		},
		"another service": {contents: `{"messaging": {"kind": "teams"}}`, want: 3, prompt: clitest.UnusedPrompt},
		"a blank client ID": {
			contents: slackUserTokenFile, want: 2,
			prompt: func(*testing.T) cmdkit.Prompt { return asking(nil, new([]string), new([]string)) },
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			if tt.contents != "" {
				clitest.WriteFile(t, clitest.Home(t), tt.contents)
			}

			// Act
			_, err := clitest.RunGuided(t, dir, tt.prompt(t), "slack", "login")

			// Assert
			wantExit(t, err, tt.want)
		})
	}
}

func TestSlackLoginWithNoTerminalSaysToRunItAtOne(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)
	prompt := cmdkit.Prompt{Line: clitest.AnswersThenEnds(), Secret: clitest.AnswersThenEnds()}

	// Act
	_, err := clitest.RunGuided(t, dir, prompt, "slack", "login")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "at a terminal") {
		t.Errorf("slack login with stdin closed = %v, want it to say to run it at a terminal", err)
	}

	wantExit(t, err, 2)
	unchanged(t, path, slackAppFile)
}

func TestSlackLoginThatSlackRefusesLeavesTheFileAsItWas(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{
		slackRefresh: {Status: http.StatusOK, Body: `{"ok":false,"error":"invalid_code_verifier"}`},
	})
	person := browserOpening(t, 0, approving(theCode))
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	_, err := clitest.RunGuided(t, dir, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if !errors.Is(err, slackauth.ErrExchangeRefused) || !strings.Contains(err.Error(), "invalid_code_verifier") ||
		strings.Contains(err.Error(), theCode) {
		t.Errorf("slack login = %v, want Slack's refusal named, and nothing of the code", err)
	}

	unchanged(t, path, slackAppFile)
	wantExit(t, err, 3)
}

// slackExchanging is a Slack that exchanges a login's code, doing changed
// first, and answers auth.test for ana in Acme, for a login that fails once
// Slack has given the pair. It points the commands at itself until the test
// ends.
func slackExchanging(t *testing.T, changed func()) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		answer := `{"ok":true,"team":"Acme","user":"ana","team_id":"` + clitest.SlackWorkspace + `"}`

		if request.URL.Path == slackRefresh {
			changed()

			answer = slackInstalled
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	clitest.SetVariable(t, credentials.SlackAPIVariable, server.URL)
}

func TestSlackLoginStopsWhenAnAnswerCannotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackUserTokenFile)
	broken := func(string) (string, error) { return "", errPromptBroke }

	// Act
	_, err := clitest.RunGuided(t, dir, cmdkit.Prompt{Line: broken, Secret: broken}, "slack", "login")

	// Assert
	if !errors.Is(err, errPromptBroke) {
		t.Errorf("slack login = %v, want the failed read surfaced", err)
	}

	unchanged(t, path, slackUserTokenFile)
}

func TestSlackLoginWithAFileThatDoesNotParseAsksNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), `{`)

	// Act
	_, err := clitest.RunGuided(t, dir, clitest.UnusedPrompt(t), "slack", "login")

	// Assert
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("slack login = %v, want it to name the file it cannot read, %s", err, path)
	}

	wantExit(t, err, 3)
}

func TestSlackLoginThatCannotKeepThePairSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	// The file keeps the token; it stops parsing while Slack answers the
	// exchange.
	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)
	slackExchanging(t, clitest.BreakFile(t, path))
	person := browserOpening(t, 0, approving(theCode))

	// Act
	_, err := clitest.RunGuided(t, dir, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if !errors.Is(err, slackauth.ErrNotKept) {
		t.Errorf("slack login = %v, want slackauth.ErrNotKept", err)
	}
}

func TestSlackLoginThatCannotWriteItsFileOpensNoBrowser(t *testing.T) {
	t.Parallel()

	// Arrange
	if os.Geteuid() == 0 {
		t.Skip("root writes into a directory whatever its mode, so the save would succeed")
	}

	// The home file, which keeps the pair and the app, sits in a directory
	// nothing can be written in; the state directory the locks are taken in
	// stays writable, so it is the file's write that is refused.
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), State: t.TempDir()}
	home := clitest.WriteFile(t, where.Home, slackUserTokenFile)
	opened := browserRecording(t)

	var exchanges atomic.Int32

	slackExchanging(t, func() { exchanges.Add(1) })

	err := os.Chmod(where.Home, 0o500)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(where.Home, 0o700) })

	// Act
	_, err = clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	if !errors.Is(err, slackauth.ErrKeepRefused) || !errors.Is(err, fs.ErrPermission) ||
		!strings.Contains(err.Error(), home) || exchanges.Load() != 0 {
		t.Errorf("slack login = %v after %d exchanges; want the write to %s refused before the browser opens",
			err, exchanges.Load(), home)
	}

	wantExit(t, err, 1)
	unchanged(t, home, slackUserTokenFile)
	nothingOpened(t, opened)
}

func TestSlackLoginWhoseTokenSlackThenRefusesSaysSoHavingKeptIt(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{
		slackRefresh:          {Status: http.StatusOK, Body: slackInstalled},
		clitest.SlackAuthTest: {Status: http.StatusOK, Body: `{"ok":false,"error":"invalid_auth"}`},
	})
	person := browserOpening(t, 0, approving(theCode))

	dir := t.TempDir()
	path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	printed, err := clitest.RunStreams(t, dir, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if err == nil || !strings.Contains(err.Error(), "invalid_auth") || strings.Contains(printed.Stderr, "Logged in") {
		t.Errorf("slack login = %v, said %q; want Slack's refusal, not a login", err, printed.Stderr)
	}

	if kept := "kept the token in the configuration file " + path; err == nil || !strings.Contains(err.Error(), kept) {
		t.Errorf("slack login = %v, want it to say it %s", err, kept)
	}

	held, readErr := os.ReadFile(path)
	if readErr != nil || !strings.Contains(string(held), renewedRefresh) {
		t.Errorf("%s holds %q (%v), want the pair Slack gave back kept", path, held, readErr)
	}

	wantExit(t, err, 3)
}

// slackRefresh is the path of Slack's oauth.v2.access, which a login's code
// is exchanged at and a user token refreshed at.
const slackRefresh = "/oauth.v2.access"

// slackRenewed is Slack's answer to a refresh it accepts: a new pair, good for
// twelve hours.
const slackRenewed = `{"ok":true,"token_type":"user",` +
	`"access_token":"xoxe.xoxp-1-new","refresh_token":"xoxe-1-next","expires_in":43200}`

// slackInstalled is Slack's answer to a login's code it accepts: the user
// token's first pair, authed_user's, good for twelve hours.
const slackInstalled = `{"ok":true,"app_id":"A0APP","team":{"id":"` + clitest.SlackWorkspace + `"},` +
	`"authed_user":{"id":"U0ANA","scope":"chat:write","token_type":"user",` +
	`"access_token":"xoxe.xoxp-1-new","refresh_token":"xoxe-1-next","expires_in":43200}}`

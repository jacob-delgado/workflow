// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// `workflow slack login` through the browser: where it sends a person, what
// it shows and never shows, the redirect it refuses, the port it cannot
// take, and the wait a Ctrl+C ends.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/loopback"
	"github.com/jacob-delgado/workflow/internal/slackauth"
)

func TestSlackLoginSendsTheBrowserToSlackForTheAppAndBackHere(t *testing.T) {
	t.Parallel()

	// Arrange
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 0, approving(theCode))
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	_, err := clitest.RunGuided(t, dir, loginTyped(), "slack", "login")

	// Assert
	browsed := awaitBrowsed(t, person)
	start, parseErr := url.Parse(browsed.opened)

	if err != nil || parseErr != nil || start.Host != "localhost:"+start.Port() || start.Path != "/slack/login" {
		t.Fatalf("slack login = %v, opening %q; want the browser opened at localhost's /slack/login", err, browsed.opened)
	}

	want := map[string]string{
		"client_id": clitest.SlackClientID, "user_scope": slackauth.UserScopes, "code_challenge_method": "S256",
		"redirect_uri": "http://localhost:" + start.Port() + slackauth.RedirectPath,
	}
	for name, value := range want {
		if got := browsed.authorize.Get(name); got != value {
			t.Errorf("the authorize page was sent %s %q, want %q", name, got, value)
		}
	}
}

func TestSlackLoginShowsWhereToLogInAndNothingSecret(t *testing.T) {
	t.Parallel()

	// Arrange
	seen := slackSeeingTheExchange(t)
	person := browserOpening(t, 0, approving(theCode))
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	printed, err := clitest.RunStreams(t, dir, loginTyped(), "slack", "login")

	// Assert
	browsed := awaitBrowsed(t, person)
	shown := printed.Stdout + printed.Stderr
	verifier := seen.verifier()

	if err != nil || !strings.Contains(printed.Stderr, browsed.opened) {
		t.Errorf("slack login = %v, saying %q; want the address it opened shown, for a person to open", err, shown)
	}

	for what, secret := range map[string]string{
		"the state": browsed.authorize.Get(stateParameter), "the challenge": browsed.authorize.Get("code_challenge"),
		"the code": theCode, "the verifier": verifier, "the access token": "xoxe.xoxp-1-new",
		"the refresh token": renewedRefresh,
	} {
		if secret == "" || strings.Contains(shown, secret) {
			t.Errorf("slack login showed %s, %q:\n%s", what, secret, shown)
		}
	}
}

// exchangeSeen is the form a Slack on this machine was sent at oauth.v2.access.
type exchangeSeen struct {
	lock sync.Mutex
	form url.Values
}

// verifier is the code_verifier the exchange sent.
func (e *exchangeSeen) verifier() string {
	e.lock.Lock()
	defer e.lock.Unlock()

	return e.form.Get("code_verifier")
}

// slackSeeingTheExchange is a Slack that keeps the form a login's exchange
// sends, and answers it and auth.test as clitest.FakeSlack does.
func slackSeeingTheExchange(t *testing.T) *exchangeSeen {
	t.Helper()

	seen := &exchangeSeen{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		answer := `{"ok":true,"team":"Acme","user":"ana","team_id":"` + clitest.SlackWorkspace + `"}`

		if request.URL.Path == slackRefresh {
			body, _ := io.ReadAll(request.Body)
			form, _ := url.ParseQuery(string(body))

			seen.lock.Lock()
			seen.form = form
			seen.lock.Unlock()

			answer = slackInstalled
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	clitest.SetVariable(t, credentials.SlackAPIVariable, server.URL)

	return seen
}

func TestSlackLoginExchangesTheCodeWithTheVerifierOfItsChallenge(t *testing.T) {
	t.Parallel()

	// Arrange
	seen := slackSeeingTheExchange(t)
	person := browserOpening(t, 0, approving(theCode))
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	_, err := clitest.RunGuided(t, dir, loginTyped(), "slack", "login")

	// Assert
	browsed := awaitBrowsed(t, person)

	seen.lock.Lock()
	form := seen.form
	seen.lock.Unlock()

	hashed := sha256.Sum256([]byte(form.Get("code_verifier")))

	if err != nil || form.Get("code") != theCode || form.Get("client_id") != clitest.SlackClientID ||
		form.Get("redirect_uri") != browsed.authorize.Get("redirect_uri") || form.Has("client_secret") ||
		base64.RawURLEncoding.EncodeToString(hashed[:]) != browsed.authorize.Get("code_challenge") {
		t.Errorf("slack login = %v, exchanging %v; want the code, the app, the same redirect and the verifier "+
			"whose SHA-256 the authorize page was sent, and no client secret", err, form)
	}
}

func TestSlackLoginRefusesARedirectThatIsNotItsOwn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		says slackSays
		want error
	}{
		"another state": {
			says: func(url.Values) url.Values { return url.Values{"code": {theCode}, stateParameter: {"forged-state"}} },
			want: slackauth.ErrStateMismatch,
		},
		"declined": {
			says: func(authorize url.Values) url.Values {
				return url.Values{"error": {"access_denied"}, stateParameter: {authorize.Get(stateParameter)}}
			},
			want: slackauth.ErrNotAuthorized,
		},
		"no code": {
			says: func(authorize url.Values) url.Values {
				return url.Values{stateParameter: {authorize.Get(stateParameter)}}
			},
			want: slackauth.ErrNoCode,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			slack := clitest.FakeSlack(t, map[string]clitest.SlackAnswer{
				slackRefresh: {Status: http.StatusOK, Body: slackInstalled},
			})
			person := browserOpening(t, 0, tt.says)
			dir := t.TempDir()
			path := clitest.WriteFile(t, clitest.Home(t), slackAppFile)

			// Act
			_, err := clitest.RunGuided(t, dir, loginTyped(), "slack", "login")

			// Assert
			browsed := awaitBrowsed(t, person)

			if !errors.Is(err, tt.want) || slack.Count(slackRefresh) != 0 ||
				browsed.back.status != http.StatusBadRequest || !strings.Contains(browsed.back.page, "did not finish") {
				t.Errorf("slack login = %v after %d exchanges, the browser told %d %q; want %v, nothing "+
					"exchanged, and the browser told the login did not finish", err, slack.Count(slackRefresh),
					browsed.back.status, browsed.back.page, tt.want)
			}

			wantExit(t, err, 1)
			unchanged(t, path, slackAppFile)
		})
	}
}

func TestSlackLoginRefusesAPortInUseNamingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	taken, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = taken.Close() })

	_, port, _ := net.SplitHostPort(taken.Addr().String())
	number, _ := strconv.Atoi(port)
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), LoginPort: number}
	path := clitest.WriteFile(t, where.Home, slackAppFile)
	opened := browserRecording(t)

	// Act
	_, err = clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	if !errors.Is(err, loopback.ErrPortInUse) || !strings.Contains(err.Error(), port) {
		t.Errorf("slack login = %v, want the port %s named as in use", err, port)
	}

	wantExit(t, err, 4)
	unchanged(t, path, slackAppFile)
	nothingOpened(t, opened)
}

func TestSlackLoginWhoseBrowserDoesNotOpenSaysToOpenTheAddressAndWaits(t *testing.T) {
	t.Parallel()

	// Arrange
	// The opener fails, and the person opens the address themselves.
	clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
	person := browserOpening(t, 1, approving(theCode))
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), slackAppFile)

	// Act
	printed, err := clitest.RunStreams(t, dir, loginTyped(), "slack", "login")

	// Assert
	awaitBrowsed(t, person)

	if err != nil || !strings.Contains(printed.Stderr, "could not open a browser") ||
		!strings.Contains(printed.Stderr, "Logged in to Slack") {
		t.Errorf("slack login = %v, saying %q; want it to say to open the address and to log in once it is",
			err, printed.Stderr)
	}
}

func TestSlackLoginAnswersTheBrowserWhileWhatTheOpenerStartedRunsOn(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		// A browser the opener starts keeps the opener's output open.
		"a browser left running": "sleep 20 &\nexit 0\n",
		// xdg-open's generic mode runs $BROWSER in the foreground.
		"an opener that stays": "exec sleep 20\n",
	}

	for name, rest := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			clitest.FakeSlack(t, map[string]clitest.SlackAnswer{slackRefresh: {Status: http.StatusOK, Body: slackInstalled}})
			person := browserComingBack(browserThen(t, rest), approving(theCode))
			dir := t.TempDir()
			clitest.WriteFile(t, clitest.Home(t), slackAppFile)

			// Act
			printed, err := clitest.RunStreams(t, dir, loginTyped(), "slack", "login")

			// Assert
			awaitBrowsed(t, person)

			if err != nil || !strings.Contains(printed.Stderr, "Logged in to Slack") {
				t.Errorf("slack login = %v, saying %q; want it logged in while the browser runs on", err, printed.Stderr)
			}
		})
	}
}

func TestSlackLoginTheBrowserNeverComesBackToSaysWhatToDo(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), LoginWait: 300 * time.Millisecond}
	clitest.WriteFile(t, where.Home, slackAppFile)
	browserRecording(t)

	// Act
	_, err := clitest.RunStreamsAt(t, where, loginTyped(), "slack", "login")

	// Assert
	if !errors.Is(err, loopback.ErrTimedOut) {
		t.Fatalf("slack login = %v, want it to have stopped waiting for the browser", err)
	}

	for _, remedy := range []string{"300ms", "/slack/login", "ssh -L", "PKCE", "/slack/callback", "slack login` again"} {
		if !strings.Contains(err.Error(), remedy) {
			t.Errorf("slack login = %q, want it to say %q of what to do", err, remedy)
		}
	}

	wantExit(t, err, 1)
}

func TestSlackLoginWaitingForTheBrowserEndsWithACtrlC(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t)}
	path := clitest.WriteFile(t, where.Home, slackAppFile)
	browserRecording(t)

	ctx, interrupt := context.WithCancel(t.Context())
	time.AfterFunc(500*time.Millisecond, interrupt)

	root := cli.NewRootCmdOver(loginTyped(), nil, nil, clitest.EnvironmentFor(t, where))
	root.SetArgs(slackLoginArgs())
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	started := time.Now()

	// Act
	err := root.ExecuteContext(ctx)

	// Assert
	if !errors.Is(err, context.Canceled) || time.Since(started) > 5*time.Second {
		t.Errorf("slack login = %v after %v, want it ended by the Ctrl+C at once", err, time.Since(started))
	}

	wantExit(t, err, 130)
	unchanged(t, path, slackAppFile)
}

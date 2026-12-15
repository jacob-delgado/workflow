// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// WORKFLOW_SLACK_API points every Slack Web API request at another address —
// a fake under test, or a proxy — and since each of those requests carries the
// Slack user token, it takes only an address that keeps the token off the
// wire in clear text: https://, or http:// to this machine.

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// loggedInToken is the Slack user token loggedIn keeps.
const loggedInToken = "xoxe.xoxp-1-logged-in"

// loggedIn is a configuration file keeping a Slack user token good for an
// hour, so a post sends it without refreshing it first.
func loggedIn(t *testing.T) config.Config {
	t.Helper()

	path := filepath.Join(t.TempDir(), config.FileName)
	contents := `{"messaging": {"kind": "slack", "client_id": "1234.5678", "client_secret": "client-secret-9999",` +
		` "refresh_token": "xoxe-1-refresh", "access_token": "` + loggedInToken + `",` +
		` "expires_at": "` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `", "channel": "#dev"}}`

	err := os.WriteFile(path, []byte(contents), config.FileMode)
	if err != nil {
		t.Fatalf("writing the configuration: %v", err)
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the configuration: %v", err)
	}

	return cfg
}

// slackSeen is a fake Slack that accepts every post and keeps the
// Authorization header of each request it is sent.
type slackSeen struct {
	lock    sync.Mutex
	bearers []string
}

// start serves the fake until the test ends, and is its port.
func (s *slackSeen) start(t *testing.T) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		s.lock.Lock()
		s.bearers = append(s.bearers, request.Header.Get("Authorization"))
		s.lock.Unlock()

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(server.Close)

	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatalf("reading the fake's port: %v", err)
	}

	return port
}

// seen is every Authorization header the fake was sent.
func (s *slackSeen) seen() []string {
	s.lock.Lock()
	defer s.lock.Unlock()

	return append([]string(nil), s.bearers...)
}

func TestASlackAddressOnThisMachineIsAskedInsteadOfSlack(t *testing.T) {
	for name, host := range map[string]string{"an IP address": "127.0.0.1", "its name": "localhost"} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			var slack slackSeen

			port := slack.start(t)
			t.Setenv(credentials.SlackAPIVariable, "http://"+net.JoinHostPort(host, port))
			seams := wired(t, loggedIn(t), onOrigin(t.TempDir(), ""), nil).Messaging

			// Act
			err := seams.Post(t.Context(), "", "hi")
			// Assert
			if err != nil {
				t.Fatalf("Post = %v, want it accepted by the fake", err)
			}

			if seen := slack.seen(); len(seen) != 1 || seen[0] != "Bearer "+loggedInToken {
				t.Errorf("the fake was sent %q, want the post with the user token", seen)
			}
		})
	}
}

func TestAPostFromARepositoryFindsTheUserTokenTheHomeFileKeeps(t *testing.T) {
	// Arrange
	var slack slackSeen

	t.Setenv(credentials.SlackAPIVariable, "http://"+net.JoinHostPort("127.0.0.1", slack.start(t)))

	home := loggedIn(t).Path
	repo := filepath.Join(t.TempDir(), config.FileName)

	err := os.WriteFile(repo, []byte(`{"jira": {"project": "OSS"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing the repository's file: %v", err)
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: home, Repo: repo})
	if err != nil {
		t.Fatalf("loading the layers: %v", err)
	}

	seams := wired(t, cfg, onOrigin(t.TempDir(), ""), nil).Messaging

	// Act
	err = seams.Post(t.Context(), "", "hi")

	// Assert
	if seen := slack.seen(); err != nil || len(seen) != 1 || seen[0] != "Bearer "+loggedInToken {
		t.Errorf("Post = %v, the fake was sent %q; want the post with the home file's user token", err, seen)
	}
}

func TestASlackAddressInClearTextOffThisMachineSendsNothing(t *testing.T) {
	for name, address := range map[string]func(port string) string{
		// 0.0.0.0 reaches this machine's listeners on Linux and macOS, so
		// anything sent would arrive at the fake; it is no loopback address.
		"http to an address that is not loopback": func(port string) string { return "http://0.0.0.0:" + port },
		"http to a name that is not this machine's": func(port string) string {
			return "http://slack.example.invalid:" + port
		},
		"no scheme at all": func(port string) string { return "127.0.0.1:" + port },
		"another scheme":   func(port string) string { return "ftp://127.0.0.1:" + port },
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			var slack slackSeen

			t.Setenv(credentials.SlackAPIVariable, address(slack.start(t)))
			seams := wired(t, loggedIn(t), onOrigin(t.TempDir(), ""), nil).Messaging

			// Act
			err := seams.Post(t.Context(), "", "hi")

			// Assert
			if !errors.Is(err, wiring.ErrSlackAPIRefused) || !strings.Contains(err.Error(), credentials.SlackAPIVariable) {
				t.Errorf("Post = %v, want the address refused, naming %s", err, credentials.SlackAPIVariable)
			}

			if seen := slack.seen(); len(seen) != 0 {
				t.Errorf("the fake was sent %q, want nothing sent and the token kept", seen)
			}
		})
	}
}

func TestAnHTTPSSlackAddressAnywhereIsAsked(t *testing.T) {
	// Arrange
	// The fake's certificate is one no system trusts, so the handshake fails
	// and nothing is sent; that a connection arrives is what shows the
	// address was taken.
	var connections atomic.Int32

	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	t.Setenv(credentials.SlackAPIVariable, server.URL)
	seams := wired(t, loggedIn(t), onOrigin(t.TempDir(), ""), nil).Messaging

	// Act
	err := seams.Post(t.Context(), "", "hi")

	// Assert
	if errors.Is(err, wiring.ErrSlackAPIRefused) || connections.Load() == 0 {
		t.Errorf("Post = %v after %d connections, want the https address asked", err, connections.Load())
	}
}

// slackProxy is an https address off this machine the Slack API variable
// can name.
const slackProxy = "https://slack-proxy.example.com"

// namingSlackAPI is an environment whose Slack API variable names address,
// over the keychain system finds.
func namingSlackAPI(address string, system keychain.Memo) wiring.Environment {
	return wiring.Environment{
		Getenv: func(name string) string {
			if name == credentials.SlackAPIVariable {
				return address
			}

			return ""
		},
		Keychain: system,
	}
}

func TestTheSlackAPIUnderEachStore(t *testing.T) {
	t.Parallel()

	noKeychain := keychain.Remembered(keychain.Platform{GOOS: linuxOS})
	cases := map[string]struct {
		address string
		system  keychain.Memo
		want    string
	}{
		"off this machine, under the keychain, is Slack's own": {
			address: slackProxy, system: onMacOS(&fakeSecurity{}), want: messaging.APIBase,
		},
		"on this machine, under the keychain, is asked": {
			address: "http://127.0.0.1:8080", system: onMacOS(&fakeSecurity{}), want: "http://127.0.0.1:8080",
		},
		"off this machine, with no keychain, is asked": {address: slackProxy, system: noKeychain, want: slackProxy},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			base, _ := namingSlackAPI(tt.address, tt.system).SlackAPI(t.Context(), nil)

			// Assert
			if base != tt.want {
				t.Errorf("SlackAPI asks %q, want %q", base, tt.want)
			}
		})
	}
}

// itemToken is the Slack user token the keychain's item keeps.
const itemToken = "xoxe.xoxp-1-item"

func TestAPostUnderTheKeychainSendsTheItemsTokenAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	var slack slackSeen

	expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	security := &fakeSecurity{kept: `{"client_secret":"client-secret-item","refresh_token":"xoxe-1-item",` +
		`"access_token":"` + itemToken + `","expires_at":"` + expires + `"}`}
	env := namingSlackAPI("http://"+net.JoinHostPort("127.0.0.1", slack.start(t)), onMacOS(security))
	env.StateDir, env.LookPath = stateDirAt(t.TempDir()), proc.LookPath
	deps, _ := env.Deps(t.Context(), loggedIn(t), onOrigin(t.TempDir(), ""), nil)

	// Act
	err := deps.Messaging.Post(t.Context(), "", "hi")

	// Assert
	if seen := slack.seen(); err != nil || len(seen) != 1 || seen[0] != "Bearer "+itemToken {
		t.Errorf("Post = %v, the fake was sent %q; want the post with the keychain item's token alone", err, seen)
	}
}

func TestARefreshUnderTheKeychainSpendsTheItemsPairAndLeavesTheFileAsItWas(t *testing.T) {
	t.Parallel()

	// Arrange
	slack := &slackRefreshes{answer: renewedPair}
	ranOut := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	security := &fakeSecurity{kept: `{"client_secret":"client-secret-item","refresh_token":"xoxe-1-item",` +
		`"access_token":"` + itemToken + `","expires_at":"` + ranOut + `"}`}
	cfg := runOut(t)

	before, err := os.ReadFile(cfg.Path)
	if err != nil {
		t.Fatalf("reading the file: %v", err)
	}

	source := keeping(stateIn(stateDirAt(t.TempDir())), onMacOS(security)).SlackToken(cfg, slack.do)

	// Act
	token, err := source(t.Context(), "")

	// Assert
	if err != nil || token.Reveal() != renewedAccess || len(slack.spent) != 1 || slack.spent[0] != "xoxe-1-item" ||
		!strings.Contains(security.held(), renewedRefresh) {
		t.Errorf("the token = %v after refreshing with %q, the keychain holds %q; want the item's refresh token "+
			"spent and the renewed pair kept in the item", err, slack.spent, security.held())
	}

	after, readErr := os.ReadFile(cfg.Path)
	if readErr != nil || string(after) != string(before) {
		t.Errorf("the file = %q (%v), want it byte for byte as it was:\n%s", after, readErr, before)
	}
}

// teamWebhook is the name a keychain keeps the tests' webhook under.
const teamWebhook = "team"

// connectionsTo is an https server whose certificate no system trusts, so a
// post's handshake fails and nothing is sent, and how many connections it
// was opened: that one arrives shows the address was taken.
func connectionsTo(t *testing.T) (string, *atomic.Int32) {
	t.Helper()

	var connections atomic.Int32

	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)

	return server.URL, &connections
}

func TestAPostUnderTheKeychainGoesToTheWebhookItNames(t *testing.T) {
	t.Parallel()

	// Arrange
	kept, toKept := connectionsTo(t)
	inFile, toFile := connectionsTo(t)
	_, system := macOSHolding(map[string]string{"workflow-webhook team": kept})
	env := namingSlackAPI("", system)
	env.StateDir, env.LookPath = stateDirAt(t.TempDir()), proc.LookPath
	cfg := config.Config{Messaging: config.Messaging{Webhook: teamWebhook, WebhookURL: config.Secret(inFile)}}
	deps, _ := env.Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	err := deps.Messaging.Post(t.Context(), "", "hi")

	// Assert
	if err == nil || toKept.Load() == 0 || toFile.Load() != 0 {
		t.Errorf("Post = %v, the kept webhook was opened %d times, the file's %d; want the kept one alone",
			err, toKept.Load(), toFile.Load())
	}
}

func TestAPostUnderTheKeychainWithNoWebhookNamedSaysHowToKeepOne(t *testing.T) {
	t.Parallel()

	// Arrange
	inFile, toFile := connectionsTo(t)
	_, system := macOSHolding(map[string]string{})
	env := namingSlackAPI("", system)
	env.StateDir, env.LookPath = stateDirAt(t.TempDir()), proc.LookPath
	cfg := config.Config{Messaging: config.Messaging{Kind: config.KindTeams, WebhookURL: config.Secret(inFile)}}
	deps, _ := env.Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	err := deps.Messaging.Post(t.Context(), "", "hi")

	// Assert
	if !errors.Is(err, messaging.ErrNoCredential) || !strings.Contains(err.Error(), "workflow secret set webhook") ||
		toFile.Load() != 0 {
		t.Errorf("Post = %v, the file's webhook opened %d times; want no credential, saying how to keep one",
			err, toFile.Load())
	}
}

func TestAPostUnderTheKeychainWhoseWebhookIsNotKeptSaysHowToKeepIt(t *testing.T) {
	t.Parallel()

	// Arrange
	_, system := macOSHolding(map[string]string{})
	env := namingSlackAPI("", system)
	env.StateDir, env.LookPath = stateDirAt(t.TempDir()), proc.LookPath
	cfg := config.Config{Messaging: config.Messaging{Webhook: teamWebhook}}
	deps, _ := env.Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	err := deps.Messaging.Post(t.Context(), "", "hi")

	// Assert
	if !errors.Is(err, messaging.ErrNoCredential) || !strings.Contains(err.Error(), "workflow secret set webhook team") {
		t.Errorf("Post = %v, want no credential, saying how to keep the one named", err)
	}
}

func TestAPostUnderAKeychainThatCannotBeReadSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	env := namingSlackAPI("", onMacOSRunning(refusingEveryStore))
	env.StateDir, env.LookPath = stateDirAt(t.TempDir()), proc.LookPath
	cfg := config.Config{Messaging: config.Messaging{Webhook: teamWebhook}}
	deps, _ := env.Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	err := deps.Messaging.Post(t.Context(), "", "hi")

	// Assert
	if errors.Is(err, messaging.ErrNoCredential) || !strings.Contains(err.Error(), "reading the webhook team") {
		t.Errorf("Post = %v, want the keychain's failure to read, no missing credential", err)
	}
}

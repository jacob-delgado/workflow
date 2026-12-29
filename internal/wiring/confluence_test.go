// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// The Confluence seam finds its token as Jira's is found: the keychain item
// for confluence.base_url alone where a keychain keeps credentials, else the
// file, the variable, then the command; at first use, once for many asks;
// and sends it to that address alone, following no redirect.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// onTheFiles is an environment with no keychain, its store in a directory
// of the test's own, setting $WIKI_TOKEN alone.
func onTheFiles(t *testing.T) wiring.Environment {
	t.Helper()

	env := stateIn(stateDirAt(t.TempDir()))
	env.Getenv = func(name string) string {
		if name == wikiVariable {
			return "variable-token"
		}

		return ""
	}

	return env
}

// The Confluence the tests read, its item, the tokens kept for it, and the
// variable one is read from.
const (
	wikiVariable   = "WIKI_TOKEN"
	wikiAt         = "https://wiki.example.com"
	wikiItem       = "workflow-confluence " + wikiAt
	wikiKeptToken  = "confluence-kept-token-not-real"
	wikiFileToken  = "confluence-file-token-not-real"
	wikiUserAnswer = `{"type":"known","username":"ana","displayName":"Ana Example"}`
)

func TestTheConfluenceTokenIsTheKeychainItemForItsAddressAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	security, memo := onMacOSKeeping(map[string]string{wikiItem + "/" + keychainAccount: wikiKeptToken})
	process := keeping(placing(t), memo)
	settings := config.Confluence{BaseURL: wikiAt + "/", Token: wikiFileToken, TokenEnv: wikiVariable}

	// Act
	token, origin, err := process.ConfluenceToken(t.Context(), settings)

	// Assert
	if err != nil || token != wikiKeptToken || origin.Source != credentials.SourceKeychainItem ||
		origin.Name != wikiItem || strings.Join(security.items(), ",") != wikiItem+"/"+keychainAccount {
		t.Errorf("ConfluenceToken = %v, from %+v, asking %q; want the kept token from %s alone", err, origin,
			security.items(), wikiItem)
	}
}

func TestALockedOrEmptyKeychainSaysHowToKeepAConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	_, memo := onMacOSKeeping(map[string]string{})
	process := keeping(placing(t), memo)

	// Act
	_, _, err := process.ConfluenceToken(t.Context(), config.Confluence{BaseURL: wikiAt, Token: wikiFileToken})

	// Assert
	if err == nil || !strings.Contains(err.Error(), "workflow secret set confluence") ||
		strings.Contains(err.Error(), wikiFileToken) {
		t.Errorf("ConfluenceToken = %v, want it said how to keep one, the file's token unread", err)
	}
}

func TestWithNoKeychainTheConfluenceTokenIsTheFilesThenTheVariableThenTheCommand(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		settings config.Confluence
		want     string
		source   credentials.Source
	}{
		"the file's": {
			settings: config.Confluence{BaseURL: wikiAt, Token: wikiFileToken, TokenEnv: wikiVariable},
			want:     wikiFileToken, source: credentials.SourceFile,
		},
		"the variable's": {
			settings: config.Confluence{BaseURL: wikiAt, TokenEnv: wikiVariable, TokenCommand: "wiki-token"},
			want:     "variable-token", source: credentials.SourceVariable,
		},
		"the command's": {
			settings: config.Confluence{BaseURL: wikiAt, TokenCommand: "wiki-token"},
			want:     "command-token", source: credentials.SourceProgram,
		},
		"none, with no Confluence": {settings: config.Confluence{}, want: "", source: credentials.SourceNone},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			settings := tt.settings
			if settings.TokenCommand != "" {
				settings.TokenCommand = writeTokenCommand(t, "printf 'command-token\\n'\n").command
			}

			// Act
			token, origin, err := onTheFiles(t).ConfluenceToken(t.Context(), settings)

			// Assert
			if err != nil || token.Reveal() != tt.want || origin.Source != tt.source {
				t.Errorf("ConfluenceToken = %q from %+v (%v), want %q from %v", token, origin, err, tt.want, tt.source)
			}
		})
	}
}

func TestAConfluenceTokenCommandThatFailsIsNeverQuoted(t *testing.T) {
	t.Parallel()

	// Arrange
	command := writeTokenCommand(t, "printf 'the secret is hunter2\\n' >&2\nexit 1\n")
	settings := config.Confluence{BaseURL: wikiAt, TokenCommand: command.command}

	// Act
	_, _, err := onTheFiles(t).ConfluenceToken(t.Context(), settings)

	// Assert
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("ConfluenceToken = %v, want a failure quoting nothing the command printed", err)
	}
}

func TestAConfluenceTokenSourceThatGivesNothingIsNoCredential(t *testing.T) {
	t.Parallel()

	// Arrange
	settings := config.Confluence{BaseURL: wikiAt, TokenCommand: writeTokenCommand(t, "printf '\\n'\n").command}
	deps := onTheFiles(t).ConfluenceDeps(config.Config{Confluence: settings}, nil)

	// Act
	_, err := deps.Search(t.Context(), "type = page", confluence.Cursor{}, 1)

	// Assert
	if !errors.Is(err, confluence.ErrNoCredential) {
		t.Errorf("Search = %v, want ErrNoCredential", err)
	}
}

func TestNoConfluenceIsNotConfigured(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := processEnvironment().ConfluenceDeps(config.Config{}, nil)

	// Act
	_, searchErr := deps.Search(t.Context(), "type = page", confluence.Cursor{}, 1)
	_, pageErr := deps.Page(t.Context(), confluence.PageRef{ID: "1"})
	_, referenceErr := deps.Reference("https://wiki.example.com/display/DOCS/x")

	// Assert
	for _, err := range []error{searchErr, pageErr, referenceErr} {
		if !errors.Is(err, confluence.ErrNotConfigured) {
			t.Errorf("a seam answered %v, want ErrNotConfigured", err)
		}
	}
}

// fakeWiki is a Confluence answering every request with answer, counting
// the requests; the configuration reaching it with token in the file.
func fakeWiki(t *testing.T, answer string) (config.Config, *atomic.Int32) {
	t.Helper()

	var asked atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		asked.Add(1)

		if request.Header.Get("Authorization") != "Bearer "+wikiFileToken {
			writer.WriteHeader(http.StatusUnauthorized)

			return
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)

	return config.Config{Confluence: config.Confluence{BaseURL: server.URL, Token: wikiFileToken}}, &asked
}

func TestTheConfluenceSeamReadsAPageByItsTitle(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg, asked := fakeWiki(t, `{"results":[{"id":"7","type":"page","title":"Runbook"}],`+
		`"id":"7","type":"page","title":"Runbook","body":{"storage":{"value":"<p>hello</p>"}}}`)
	deps := onTheFiles(t).ConfluenceDeps(cfg, nil)

	// Act
	page, err := deps.Page(t.Context(), confluence.PageRef{Space: "DOCS", Title: "Runbook"})

	// Assert
	if err != nil || page.ID != "7" || page.Text != "hello" || asked.Load() != 2 {
		t.Errorf("Page = %+v, %v after %d requests; want page 7 read once its title was found", page, err, asked.Load())
	}
}

func TestTheConfluenceSeamReadsNoPageWhereNoneHasTheTitle(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg, asked := fakeWiki(t, `{"results":[]}`)
	deps := onTheFiles(t).ConfluenceDeps(cfg, nil)

	// Act
	page, err := deps.Page(t.Context(), confluence.PageRef{Space: "DOCS", Title: "Runbook"})

	// Assert
	if !errors.Is(err, confluence.ErrNoSuchPage) || page.ID != "" || asked.Load() != 1 {
		t.Errorf("Page = %+v, %v after %d requests; want ErrNoSuchPage once the title was looked for, no page read",
			page, err, asked.Load())
	}
}

func TestTheConfluenceSeamGivesAContentsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := processEnvironment().ConfluenceDeps(config.Config{Confluence: config.Confluence{BaseURL: wikiAt}}, nil)

	// Act
	address, err := deps.Address("/display/DOCS/Runbook")

	// Assert
	if err != nil || address != wikiAt+"/display/DOCS/Runbook" {
		t.Errorf("Address = %q, %v; want the page under the configured address", address, err)
	}
}

func TestTheConfluenceTokenIsFoundOnceForManyAsks(t *testing.T) {
	t.Parallel()

	// Arrange
	command := writeTokenCommand(t, "printf '"+wikiFileToken+"\\n'\n")
	cfg, _ := fakeWiki(t, `{"results":[]}`)
	cfg.Confluence.Token, cfg.Confluence.TokenCommand = "", command.command
	deps := onTheFiles(t).ConfluenceDeps(cfg, nil)

	// Act
	for range 3 {
		_, _ = deps.Search(t.Context(), "type = page", confluence.Cursor{}, 1)
	}

	// Assert
	if command.runs() != 1 {
		t.Errorf("the token command ran %d times for three searches, want once", command.runs())
	}
}

func TestTheConfluenceSeamRefusesARedirectAndSendsNothingOn(t *testing.T) {
	t.Parallel()

	// Arrange
	var reached atomic.Bool

	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	t.Cleanup(elsewhere.Close)

	redirecting := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, elsewhere.URL+request.URL.Path, http.StatusFound)
	}))
	t.Cleanup(redirecting.Close)

	cfg := config.Config{Confluence: config.Confluence{BaseURL: redirecting.URL, Token: wikiFileToken}}
	deps := onTheFiles(t).ConfluenceDeps(cfg, nil)

	// Act
	_, err := deps.Search(t.Context(), "type = page", confluence.Cursor{}, 1)

	// Assert
	if !errors.Is(err, httpx.ErrRedirected) || reached.Load() {
		t.Errorf("Search = %v, the other server reached %t; want the redirect refused, nothing sent on", err,
			reached.Load())
	}
}

func TestARequestLogNeverRecordsTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	var logged strings.Builder

	cfg, _ := fakeWiki(t, `{"results":[]}`)
	deps := onTheFiles(t).ConfluenceDeps(cfg, wiring.NewRequestLog(&logged, nil))

	// Act
	_, err := deps.Search(t.Context(), "type = page", confluence.Cursor{}, 1)

	// Assert
	if err != nil || !strings.Contains(logged.String(), "confluence") || strings.Contains(logged.String(), wikiFileToken) {
		t.Errorf("Search = %v, logged %q; want the request outlined, the token never", err, logged.String())
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

// The configuration's confluence section travels over the API as Jira's
// does: its token masked on a read, kept when sent back masked, removed when
// sent as null.

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// The Confluence address and token the tests below keep.
const (
	wikiURL   = "https://wiki.example.com/confluence"
	wikiToken = "confluence-test-token-not-real"
)

// fileWithConfluence is a home file reaching Confluence with a token in it.
const fileWithConfluence = `{"confluence": {"base_url": "` + wikiURL + `", "token": "` + wikiToken + `"}}`

// servedOver is a server over a home file holding contents, with its path.
func servedOver(t *testing.T, contents string) (http.Handler, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), config.FileName)
	webtest.Rewrite(t, path, contents)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the file: %v", err)
	}

	return webtest.Serve(t, webserver.Deps{}, cfg), path
}

func TestReadingTheConfigMasksTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, _ := servedOver(t, fileWithConfluence)

	// Act
	read := webtest.Get(t, handler, "/api/config")

	// Assert
	out := webtest.Decode[api.Config](t, read)
	if strings.Contains(read.Body.String(), wikiToken) || out.Confluence.Token == nil ||
		!strings.HasPrefix(*out.Confluence.Token, "****") || out.Confluence.BaseURL == nil ||
		*out.Confluence.BaseURL != wikiURL {
		t.Errorf("read %s, want confluence.base_url in the clear and its token masked", read.Body.String())
	}
}

func TestTheWebConfigRoundTripKeepsConfluence(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedOver(t, fileWithConfluence)
	read := webtest.Get(t, handler, "/api/config")

	// Act
	recorder := webtest.PutConfigOver(t, handler, read.Body.String(), etagOf(read))

	// Assert
	saved, _, err := config.LoadLayersAt(config.Files{Home: path})
	if recorder.Code != http.StatusOK || err != nil || saved.Confluence.BaseURL != wikiURL ||
		saved.Confluence.Token != wikiToken {
		t.Errorf("status %d (%v), saved %q with the token kept %t; want the section saved as it was read",
			recorder.Code, err, saved.Confluence.BaseURL, saved.Confluence.Token == wikiToken)
	}
}

func TestANullConfluenceTokenRemovesIt(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedOver(t, fileWithConfluence)
	read := webtest.Get(t, handler, "/api/config")
	posted := webtest.Decode[api.Config](t, read)
	posted.Confluence.Token = nil

	// Act
	recorder := webtest.PutConfigOver(t, handler, body(t, posted), etagOf(read))

	// Assert
	saved, _, err := config.LoadLayersAt(config.Files{Home: path})
	if recorder.Code != http.StatusOK || err != nil || saved.Confluence.Token != "" {
		t.Errorf("status %d (%v), a token kept %t; want the Confluence token removed",
			recorder.Code, err, saved.Confluence.Token != "")
	}
}

func TestTheSnapshotListsAnIgnoredConfluenceTokenWithItsFix(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()
	path := filepath.Join(home, config.FileName)
	webtest.Rewrite(t, path, `{"confluence": {"base_url": "`+wikiURL+`"}}`)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the served file: %v", err)
	}

	deps := webtest.FilledDeps()
	deps.Credentials = config.CredentialStoreMacOSKeychain
	deps.Repositories.Home = home
	deps.Repositories.Here.Config = config.Files{Home: path}
	handler := webtest.ServeWith(t, deps, cfg, webserver.Info{})
	webtest.Rewrite(t, path, fileWithConfluence)

	// Act
	body := webtest.StreamOnce(t, handler, "/api/events").Body.String()

	// Assert
	got := webtest.FirstSnapshot(t, body).Credentials
	want := "home_file ~/.workflow.json confluence.token"
	fix := "Keep it with `workflow secret set confluence`, then remove it from there."

	if shown := shownIgnored(got); len(shown) != 1 || shown[0] != want || got.Ignored[0].Fix != fix {
		t.Errorf("credentials.ignored = %q; want %q with %q", shown, want, fix)
	}

	if strings.Contains(body, wikiToken) {
		t.Errorf("the frame carries the Confluence token:\n%s", body)
	}
}

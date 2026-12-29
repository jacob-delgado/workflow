// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

// Confluence in the page's first run: its token checked with Confluence
// before anything is written, and kept as Jira's is.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// Confluence's answers the page's first run sends.
const (
	setupConfluence      = "https://wiki.internal.example"
	setupConfluenceToken = "typed-wiki-token-6150"
)

// confluence answers who the token is with the run's Confluence status.
func (r *firstRun) confluence(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: r.confluenceStatus, Header: http.Header{"Content-Type": {"application/json"}},
		Body:    io.NopCloser(strings.NewReader(`{"type":"known","username":"ana","displayName":"Ana Example"}`)),
		Request: request,
	}, nil
}

// confluenceSetupBody is a request to set up in the repository with Jira's
// and Confluence's typed tokens, unchecked when keep says, Confluence at
// address.
func confluenceSetupBody(t *testing.T, address string, keep bool) string {
	t.Helper()

	body, err := json.Marshal(api.SetupRequest{
		Place: api.SetupPlaceNameRepository, JiraBaseURL: setupJira, JiraToken: setupToken,
		ConfluenceBaseURL: address, ConfluenceToken: setupConfluenceToken, WebhookURL: "", KeepUnchecked: keep,
	})
	if err != nil {
		t.Fatalf("encoding the request: %v", err)
	}

	return string(body)
}

func TestSetupChecksConfluenceAndKeepsItsTokenInItsKeychainItem(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.keychain = true

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath,
		confluenceSetupBody(t, setupConfluence, false))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if recorder.Code != http.StatusOK || result.ConfluenceUser != "Ana Example (ana)" ||
		strings.Contains(recorder.Body.String(), setupConfluenceToken) {
		t.Fatalf("status %d, body %s; want Ana named and no token", recorder.Code, recorder.Body.String())
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Repo: run.where.Path(setup.Repository)})
	if err != nil || cfg.Confluence.BaseURL != setupConfluence || cfg.Confluence.Token != "" ||
		run.items[keychain.ConfluenceToken(setupConfluence)] != setupConfluenceToken {
		t.Errorf("wrote %+v (%v), want Confluence's address, its token in its keychain item alone",
			cfg.Redacted().Confluence, err)
	}
}

func TestSetupNamesConfluencesCheckThatDidNotPass(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		status int
		want   string
	}{
		"no Confluence there":     {status: http.StatusNotFound, want: "no Confluence answers"},
		"something else":          {status: http.StatusTeapot, want: "Confluence could not check the token"},
		"Confluence is refused":   {status: http.StatusUnauthorized, want: "Confluence did not accept"},
		"Confluence is forbidden": {status: http.StatusForbidden, want: "Confluence did not accept"},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run := newFirstRun(t, http.StatusOK)
			run.confluenceStatus = each.status

			// Act
			recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath,
				confluenceSetupBody(t, setupConfluence, false))

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			_, statErr := os.Stat(run.where.Path(setup.Repository))

			if failure.Code != api.ProblemCodeCheckFailed || !strings.Contains(failure.Detail, each.want) ||
				!errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("problem %+v, file %v; want check_failed saying %q, nothing written", failure, statErr, each.want)
			}
		})
	}
}

func TestSetupKeepsAConfluenceTokenUncheckedWhenAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)
	run.confluenceStatus = http.StatusUnauthorized

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath,
		confluenceSetupBody(t, setupConfluence, true))

	// Assert
	result := webtest.Decode[api.SetupResult](t, recorder)
	if recorder.Code != http.StatusOK || result.ConfluenceUser != "" {
		t.Errorf("status %d, result %+v; want the file written with Confluence unchecked", recorder.Code, result)
	}
}

func TestSetupNeverKeepsAConfluenceAddressThatIsNotOne(t *testing.T) {
	t.Parallel()

	// Arrange
	run := newFirstRun(t, http.StatusOK)

	// Act
	recorder := webtest.Send(t, run.handler(t), http.MethodPost, setupPath,
		confluenceSetupBody(t, "https://ana:hunter2@wiki.example.com", true))

	// Assert
	failure := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusUnprocessableEntity || failure.Code != api.ProblemCodeUnprocessable ||
		!strings.Contains(failure.Detail, "Confluence's address is not an https address") ||
		strings.Contains(failure.Detail, "hunter2") {
		t.Errorf("status %d, problem %+v; want 422 unprocessable naming Confluence's address", recorder.Code, failure)
	}
}

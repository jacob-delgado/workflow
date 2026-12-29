// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

const (
	// credentialRefused is how Jira's refusal of the configured credential is
	// told.
	credentialRefused = "did not accept the configured credential"
	// undocumentedStatus is how a status the forge does not document is told,
	// whether or not the forge explained it.
	undocumentedStatus = "does not document"
)

func TestTransitionNeverForwardsTheJiraHost(t *testing.T) {
	t.Parallel()

	// Each failure Jira's client can answer a move with, carrying the host the
	// way the client words it; the answer says what to do, in words that tell
	// the classes apart, and never names the host.
	unprocessable := http.StatusUnprocessableEntity
	cases := map[string]struct {
		err        error
		wantStatus int
		want       string
	}{
		"a refusal": {
			err:        fmt.Errorf("%w: the workflow at https://%s forbids it", jira.ErrRejected, jiraHost),
			wantStatus: unprocessable, want: "Jira refused",
		},
		"no API at the address": {
			err:        fmt.Errorf("%w: https://%s/rest/api/2/issue/PROJ-412/transitions", jira.ErrNoAPI, jiraHost),
			wantStatus: unprocessable, want: "no Jira API answers",
		},
		// A sign-in page answering for Jira at the configured address.
		"an answer that is not JSON": {
			err:        fmt.Errorf("reading the answer from https://%s: %w", jiraHost, jira.ErrNotJSON),
			wantStatus: unprocessable, want: "no Jira API answers",
		},
		"a credential not accepted": {
			err:        fmt.Errorf("reading https://%s: %w", jiraHost, jira.ErrUnauthorized),
			wantStatus: unprocessable, want: credentialRefused,
		},
		"a credential refused": {
			err:        fmt.Errorf("reading https://%s: %w", jiraHost, jira.ErrForbidden),
			wantStatus: unprocessable, want: credentialRefused,
		},
		// Jira's client marks an explained 403 forbidden as well; the reason says
		// what the token may not do, which doctor would not find.
		"a refusal Jira explained, for what the token may do": {
			err: fmt.Errorf("%w: %w: the project at https://%s forbids it",
				jira.ErrRejected, jira.ErrForbidden, jiraHost),
			wantStatus: unprocessable, want: "Jira refused",
		},
		// The client refuses these three before it asks Jira anything, so the
		// answer names what is missing or unusable, not what Jira did.
		"no token configured": {
			err:        fmt.Errorf("reading https://%s: %w", jiraHost, jira.ErrNoCredential),
			wantStatus: unprocessable,
			want: "Jira has no token; keep it with `workflow secret set jira`, and a jira.headers value with " +
				"`workflow secret set jira-header <Name>`, or, where there is no keychain, set jira.token, or check " +
				"that jira.token_command or jira.token_env gives one; or keep jira-cli's token for the same Jira " +
				"as the home file's jira.base_url",
		},
		"a base URL that is no address": {
			err:        fmt.Errorf("reading https://%s: %w", jiraHost, config.ErrInvalidBaseURL),
			wantStatus: unprocessable, want: "jira.base_url is not a usable address",
		},
		"a base URL holding a password": {
			err:        fmt.Errorf("reading https://%s: %w", jiraHost, config.ErrCredentialInBaseURL),
			wantStatus: unprocessable, want: "jira.base_url is not a usable address",
		},
		"asked to wait": {
			err:        fmt.Errorf("reading https://%s: %w", jiraHost, askedToWait30()),
			wantStatus: http.StatusServiceUnavailable, want: webtest.WaitAndTryAgain,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := writableDeps(new([]linkCall), new([]jira.Transition))
			deps.Jira.Transition = func(context.Context, jira.Key, jira.Transition, []jira.FieldValue) error { return tt.err }

			// Act
			recorder := post(t, deps, reviewConfig(), movePath)

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != tt.wantStatus || !strings.Contains(failure.Detail, tt.want) {
				t.Errorf("status/detail = %d/%q, want %d saying %q", recorder.Code, failure.Detail, tt.wantStatus, tt.want)
			}

			if strings.Contains(recorder.Body.String(), jiraHost) {
				t.Errorf("body = %q, leaks the Jira host", recorder.Body.String())
			}
		})
	}
}

func TestAForgeFailureSaysWhatToDo(t *testing.T) {
	t.Parallel()

	// Each failure the forge's client can answer a read with, carrying the host
	// the way a wrapped error can; the answer tells the classes apart — a
	// setting or a permission to fix before one to wait out — and never names
	// the host, nor guesses at a rate limit, which the transport tells apart.
	unprocessable, unreachable := http.StatusUnprocessableEntity, http.StatusBadGateway
	cases := map[string]struct {
		cause      error
		wantStatus int
		want       string
	}{
		"no token found": {forge.ErrNoToken, unprocessable, "no forge token was found"},
		"no token found for GitLab": {
			fmt.Errorf("%w: %s", forge.ErrNoToken, forge.Sources(forge.KindGitLab, forgeHost)), unprocessable, "$GITLAB_TOKEN",
		},
		"a kind without its host":         {forge.ErrKindNeedsHost, unprocessable, "forge.kind is set without forge.host"},
		"a forge credential not accepted": {forge.ErrUnauthorized, unprocessable, "did not accept the credential"},
		"no API at the address":           {forge.ErrNoAPI, unprocessable, "no forge API answered"},
		"an answer that is not JSON":      {forge.ErrNotJSON, unprocessable, "no forge API answered"},
		"a refusal of the token":          {forge.ErrRefused, unprocessable, lacksAScope},
		"a status it does not document":   {forge.ErrUnexpectedStatus, unreachable, undocumentedStatus},
		"a status the forge explained": {
			fmt.Errorf("%w: 500 Internal Server Error", forge.ErrRejected), unreachable, undocumentedStatus,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := webtest.FilledDeps()
			deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{}, false, fmt.Errorf("reading https://%s/api/v3: %w", forgeHost, tt.cause)
			}

			// Act
			recorder := webtest.Get(t, webtest.Serve(t, deps, config.Default()), "/api/review")

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != tt.wantStatus || !strings.Contains(failure.Detail, tt.want) {
				t.Errorf("status/detail = %d/%q, want %d saying %q", recorder.Code, failure.Detail, tt.wantStatus, tt.want)
			}

			if strings.Contains(recorder.Body.String(), forgeHost) {
				t.Errorf("body = %q, leaks the forge host", recorder.Body.String())
			}

			if strings.Contains(failure.Detail, "rate limit") {
				t.Errorf("detail = %q, guesses at a rate limit", failure.Detail)
			}
		})
	}
}

func TestARateLimitAsksTheCallerToWait(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		err            error
		wantRetryAfter string
		wantWait       *int
	}{
		"a wait the upstream named": {
			err:            fmt.Errorf("searching https://%s: %w", jiraHost, askedToWait30()),
			wantRetryAfter: "30", wantWait: new(30),
		},
		"no wait named": {
			err: fmt.Errorf("searching https://%s: %w", jiraHost, httpx.ErrRateLimited),
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := webtest.FilledDeps()
			deps.Jira.SearchAfter = func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
				return jira.SearchResult{}, tt.err
			}

			// Act
			recorder := webtest.Get(t, webtest.Serve(t, deps, config.Default()), "/api/issues")

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != http.StatusServiceUnavailable || failure.Code != api.ProblemCodeRateLimited ||
				!strings.Contains(failure.Detail, webtest.WaitAndTryAgain) {
				t.Errorf("status/code/detail = %d/%s/%q, want 503/rate_limited saying %q",
					recorder.Code, failure.Code, failure.Detail, webtest.WaitAndTryAgain)
			}

			if got := recorder.Header().Get(retryAfterHeader); got != tt.wantRetryAfter {
				t.Errorf("Retry-After = %q, want %q", got, tt.wantRetryAfter)
			}

			if !equalWait(failure.RetryAfter, tt.wantWait) {
				t.Errorf("retry_after = %v, want %v", failure.RetryAfter, tt.wantWait)
			}
		})
	}
}

// retryAfterHeader is the header a rate-limited answer says how long to wait
// in, as the upstream's own answer does.
const retryAfterHeader = "Retry-After"

// askedToWait30 is an upstream's rate limit that asked for a 30-second wait.
func askedToWait30() error {
	return httpx.RateLimited(http.Header{retryAfterHeader: {"30"}})
}

// equalWait reports whether two optional waits, in seconds, are the same.
func equalWait(got, want *int) bool {
	if got == nil || want == nil {
		return got == want
	}

	return *got == *want
}

func TestAMissingIssueIsNotFoundBeforeARefusal(t *testing.T) {
	t.Parallel()

	// Jira answers a missing issue with a 404 that gives its reason, which the
	// client reports as both a missing resource and a refusal: missing wins.
	missing := fmt.Errorf("%w: %w", jira.ErrNotFound, fmt.Errorf("%w: Issue Does Not Exist", jira.ErrRejected))
	cases := map[string]struct {
		unwire func(*webserver.Deps)
		path   string
	}{
		"reading the moves": {
			unwire: func(deps *webserver.Deps) {
				deps.Jira.Transitions = func(context.Context, jira.Key) ([]jira.Transition, error) { return nil, missing }
			},
			path: movePath,
		},
		"the link": {
			unwire: func(deps *webserver.Deps) {
				deps.Jira.LinkPullRequest = func(context.Context, jira.Key, string, string) error { return missing }
			},
			path: linkPath,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := writableDeps(new([]linkCall), new([]jira.Transition))
			tt.unwire(&deps)

			// Act
			recorder := post(t, deps, reviewConfig(), tt.path)

			// Assert
			failure := webtest.Decode[api.Problem](t, recorder)
			if recorder.Code != http.StatusNotFound || failure.Code != api.ProblemCodeNotFound {
				t.Errorf("status/code = %d/%s, want 404/not_found", recorder.Code, failure.Code)
			}
		})
	}
}

func TestAnAnswerThatCannotBeWrittenSaysWhatToDo(t *testing.T) {
	t.Parallel()

	// Arrange
	// The health answer's body cannot be written, so the safety net answers in
	// its place, opaque about why and plain about what to do.
	writer := &firstWriteFails{}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/health", nil)
	request.Host = webtest.LoopbackHost

	// Act
	webtest.Serve(t, webtest.FilledDeps(), config.Default()).ServeHTTP(writer, request)

	// Assert
	var failure api.Problem

	err := json.Unmarshal(writer.body.Bytes(), &failure)
	if err != nil || failure.Code != api.ProblemCodeInternal || !strings.Contains(failure.Detail, "try again") {
		t.Errorf("answer = %q (%v), want an internal problem that says to try again", writer.body.String(), err)
	}
}

func TestOnlyAFailureNoClassExplainsIsHandedToUnexpected(t *testing.T) {
	t.Parallel()

	// The internal problem's detail says nothing of its cause, so the cause goes
	// to Unexpected; a failure a class explains is answered in its own words.
	cases := map[string]struct {
		cause      error
		wantStatus int
		wantHeard  int
	}{
		"a failure no class explains": {cause: webtest.ErrSeam, wantStatus: http.StatusInternalServerError, wantHeard: 1},
		"a failure a class explains":  {cause: jira.ErrUnreachable, wantStatus: http.StatusBadGateway, wantHeard: 0},
		// Its asker has gone, or the server is stopping: no one reads the
		// answer, and nothing went wrong to hear of.
		"a read its context ended": {cause: context.Canceled, wantStatus: http.StatusInternalServerError, wantHeard: 0},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var heard []error

			deps := webtest.FilledDeps()
			deps.Jira.SearchAfter = func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
				return jira.SearchResult{}, fmt.Errorf("searching: %w", tt.cause)
			}
			deps.Unexpected = func(_ config.Config, err error) { heard = append(heard, err) }

			// Act
			recorder := webtest.Get(t, webtest.Serve(t, deps, config.Default()), "/api/issues")

			// Assert
			if recorder.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}

			if len(heard) != tt.wantHeard || (tt.wantHeard > 0 && !errors.Is(heard[0], tt.cause)) {
				t.Errorf("Unexpected heard %v, want %s %d times", heard, tt.cause, tt.wantHeard)
			}
		})
	}
}

func TestAnAnswerThatCannotBeWrittenIsHandedToUnexpected(t *testing.T) {
	t.Parallel()

	// Arrange
	var heard []error

	deps := webtest.FilledDeps()
	deps.Unexpected = func(_ config.Config, err error) { heard = append(heard, err) }

	writer := &firstWriteFails{}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/health", nil)
	request.Host = webtest.LoopbackHost

	// Act
	webtest.Serve(t, deps, config.Default()).ServeHTTP(writer, request)

	// Assert
	if len(heard) != 1 || !errors.Is(heard[0], webtest.ErrSeam) {
		t.Errorf("Unexpected heard %v, want the failed write once", heard)
	}
}

// firstWriteFails fails the first body write, as a connection can, and keeps
// what is written after it.
type firstWriteFails struct {
	header http.Header
	failed bool
	body   bytes.Buffer
}

func (f *firstWriteFails) Header() http.Header {
	if f.header == nil {
		f.header = http.Header{}
	}

	return f.header
}

func (f *firstWriteFails) Write(written []byte) (int, error) {
	if !f.failed {
		f.failed = true

		return 0, webtest.ErrSeam
	}

	kept, err := f.body.Write(written)
	if err != nil {
		return kept, fmt.Errorf("keeping the answer: %w", err)
	}

	return kept, nil
}

func (f *firstWriteFails) WriteHeader(int) {}

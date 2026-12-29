// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/httpx"
)

// token is the personal access token every client here sends, which no error
// may quote.
const token = "confluence-test-token-not-real"

// contextPath is where the fake Confluence answers, as an instance served
// under /confluence does.
const contextPath = "/confluence"

// wikiBase is a configured Confluence no request reaches, served under a
// context path.
const wikiBase = "https://wiki.example.com/confluence"

// The fixtures of an answer a page is not found by, and of one refusing a
// request.
const (
	notFoundFixture = "notfound.json"
	refusedFixture  = "refused.json"
)

// asked is every request a fake Confluence was sent, in order.
type asked struct {
	mu       sync.Mutex
	requests []*http.Request
}

// record keeps a request.
func (a *asked) record(request *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.requests = append(a.requests, request)
}

// all is every request kept.
func (a *asked) all() []*http.Request {
	a.mu.Lock()
	defer a.mu.Unlock()

	return append([]*http.Request(nil), a.requests...)
}

// fakeConfluence is a Confluence that answers every request with handle,
// and what it was asked.
func fakeConfluence(t *testing.T, handle http.HandlerFunc) (*httptest.Server, *asked) {
	t.Helper()

	requests := &asked{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.record(request)
		handle(writer, request)
	}))
	t.Cleanup(server.Close)

	return server, requests
}

// answering is a handler answering status with the JSON fixture named.
func answering(t *testing.T, status int, fixture string) http.HandlerFunc {
	t.Helper()

	body := fixtureBody(t, fixture)

	return func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json;charset=UTF-8")
		writer.WriteHeader(status)
		_, _ = writer.Write(body)
	}
}

// fixtureBody is the testdata file named.
func fixtureBody(t *testing.T, fixture string) []byte {
	t.Helper()

	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatalf("reading %s: %v", fixture, err)
	}

	return body
}

// clientOf is a client of server's Confluence under its context path,
// carrying token.
func clientOf(server *httptest.Server) confluence.Client {
	return confluence.New(server.Client().Do, config.Confluence{BaseURL: server.URL + contextPath + "/", Token: token})
}

func TestCurrentUserSendsTheTokenAsBearer(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "user.json"))

	// Act
	user, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	sent := requests.all()
	if err != nil || len(sent) != 1 {
		t.Fatalf("CurrentUser = %v after %d requests, want one answered", err, len(sent))
	}

	request := sent[0]
	if request.URL.Path != contextPath+"/rest/api/user/current" || request.Method != http.MethodGet ||
		request.Header.Get("Authorization") != "Bearer "+token || request.Header.Get("Accept") != "application/json" {
		t.Errorf("sent %s %s with Authorization %q, Accept %q; want GET of user/current under the context path, "+
			"the token as Bearer", request.Method, request.URL.Path, request.Header.Get("Authorization"),
			request.Header.Get("Accept"))
	}

	if user.Username != "ana" || user.DisplayName != "Ana Example" {
		t.Errorf("CurrentUser = %+v, want ana, Ana Example", user)
	}
}

func TestCurrentUserRefusesAnAnonymousAnswer(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "anonymous.json"))

	// Act
	_, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrUnauthorized) || !errors.Is(err, confluence.ErrServedAnonymously) {
		t.Errorf("CurrentUser = %v, want ErrUnauthorized with ErrServedAnonymously", err)
	}
}

func TestEachStatusIsToldApart(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		status  int
		fixture string
		want    error
	}{
		"401":           {status: http.StatusUnauthorized, fixture: notFoundFixture, want: confluence.ErrUnauthorized},
		"403":           {status: http.StatusForbidden, fixture: notFoundFixture, want: confluence.ErrForbidden},
		"404 explained": {status: http.StatusNotFound, fixture: notFoundFixture, want: confluence.ErrNotFound},
		"400 explained": {status: http.StatusBadRequest, fixture: refusedFixture, want: confluence.ErrRejected},
		"500": {
			status: http.StatusInternalServerError, fixture: refusedFixture, want: confluence.ErrUnexpectedStatus,
		},
		"429, rate limited": {status: http.StatusTooManyRequests, fixture: refusedFixture, want: httpx.ErrRateLimited},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			server, _ := fakeConfluence(t, answering(t, tt.status, tt.fixture))

			// Act
			_, err := clientOf(server).CurrentUser(t.Context())

			// Assert
			if !errors.Is(err, tt.want) {
				t.Errorf("CurrentUser = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestAReasonlessNotFoundIsNoAPI(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte("<html><body>Not here</body></html>"))
	})

	// Act
	_, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrNoAPI) || errors.Is(err, confluence.ErrNotFound) {
		t.Errorf("CurrentUser = %v, want ErrNoAPI alone: a missing context path, not a missing page", err)
	}
}

func TestARefusalIsToldInConfluencesMessageWithTheTokenMasked(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusBadRequest)
		_, _ = writer.Write([]byte(`{"statusCode":400,"message":"token ` + token + ` cannot \u001b[31mdo that",` +
			`"errorMessages":["not this one"]}`))
	})

	// Act
	_, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrRejected) || strings.Contains(err.Error(), token) ||
		!strings.Contains(err.Error(), "cannot") || strings.Contains(err.Error(), "\x1b") ||
		strings.Contains(err.Error(), "not this one") {
		t.Errorf("CurrentUser = %q, want Confluence's message, the token masked and no control byte", err)
	}
}

func TestAnHTMLErrorBodyIsNeverQuoted(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		writer.WriteHeader(http.StatusBadRequest)
		_, _ = writer.Write([]byte("<html><title>sign in here</title></html>"))
	})

	// Act
	_, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrRejected) || strings.Contains(err.Error(), "sign in") {
		t.Errorf("CurrentUser = %q, want a refusal that quotes nothing of an HTML body", err)
	}
}

func TestAnHTMLAnswerIsNotJSON(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<html>a sign-in page</html>"))
	})

	// Act
	_, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrNotJSON) {
		t.Errorf("CurrentUser = %v, want ErrNotJSON", err)
	}
}

func TestAnAnswerPastTheBoundIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"type":"known","displayName":"` + strings.Repeat("a", 3<<20) + `"}`))
	})

	// Act
	_, err := clientOf(server).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, httpx.ErrAnswerTooLarge) {
		t.Errorf("CurrentUser = %v, want ErrAnswerTooLarge", err)
	}
}

func TestNoTokenSendsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "user.json"))
	client := confluence.New(server.Client().Do, config.Confluence{BaseURL: server.URL})

	// Act
	_, err := client.CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrNoCredential) || len(requests.all()) != 0 {
		t.Errorf("CurrentUser = %v after %d requests, want ErrNoCredential and nothing sent", err,
			len(requests.all()))
	}
}

func TestNoBaseURLIsNotConfigured(t *testing.T) {
	t.Parallel()

	// Arrange
	client := confluence.New(nil, config.Confluence{Token: token})

	// Act
	_, err := client.CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrNotConfigured) {
		t.Errorf("CurrentUser = %v, want ErrNotConfigured", err)
	}
}

func TestABaseURLWithALoginIsRefusedUnsentAndUnquoted(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"a login":       "https://ana:sekret@wiki.example.com",
		"a query":       "https://wiki.example.com/?sekret=1",
		"http off here": "http://wiki.example.com/sekret",
	}

	for name, base := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			sent := false
			client := confluence.New(func(*http.Request) (*http.Response, error) {
				sent = true

				return nil, errors.ErrUnsupported
			}, config.Confluence{BaseURL: base, Token: token})

			// Act
			_, err := client.CurrentUser(t.Context())

			// Assert
			if !errors.Is(err, confluence.ErrBadAddress) || sent || strings.Contains(err.Error(), "sekret") {
				t.Errorf("CurrentUser = %q, sent %t; want ErrBadAddress, nothing sent and nothing quoted", err, sent)
			}
		})
	}
}

func TestAServerThatDoesNotAnswerIsUnreachable(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "user.json"))
	client := clientOf(server)
	server.Close()

	// Act
	_, err := client.CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrUnreachable) || strings.Contains(err.Error(), token) {
		t.Errorf("CurrentUser = %v, want ErrUnreachable", err)
	}
}

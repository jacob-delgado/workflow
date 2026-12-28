// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// A browser for `workflow slack login` to open: a stand-in for the platform's
// opener that writes down the address it was handed, and a person, on a
// goroutine of the test's own, who reads it, is sent on to Slack's authorize
// page, and comes back to the address Slack would send them to, with what
// the test has Slack answer.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// browserPatience is how long the person waits for the login to open the
// browser before giving up.
const browserPatience = 10 * time.Second

// errNeverOpened is a login that opened no browser in browserPatience.
var errNeverOpened = errors.New("the login never opened a browser")

// visit is what the person saw on one page: its status, what it said, and
// where it sent them on.
type visit struct {
	status   int
	page     string
	location string
}

// browsed is what the person did: the address the login opened, the
// authorize page's query it sent them on to, and the page they came back to.
// failure says why they could not, where they could not.
type browsed struct {
	opened    string
	authorize url.Values
	back      visit
	failure   string
}

// stateParameter is the parameter the authorize page is sent the login's
// state in, and the browser comes back with it in.
const stateParameter = "state"

// slackSays is what Slack sends the browser back with, from the authorize
// page's query: a code and the state, by default.
type slackSays func(authorize url.Values) url.Values

// approving is a Slack the person approves the app at: it sends the browser
// back with code and the state the authorize page carried.
func approving(code string) slackSays {
	return func(authorize url.Values) url.Values {
		return url.Values{"code": {code}, stateParameter: {authorize.Get(stateParameter)}}
	}
}

// browserOpening stands a browser in for the test's runs, exiting with
// status once it has written down what it was handed: a person who comes
// back as says has Slack send them. The returned channel gives what they did
// once they are done.
func browserOpening(t *testing.T, status int, says slackSays) <-chan browsed {
	t.Helper()

	return browserComingBack(browserExiting(t, status), says)
}

// browserComingBack is a person who opens the first address written to
// opened and comes back as says has Slack send them, on a goroutine of the
// test's own. The returned channel gives what they did once they are done.
func browserComingBack(opened string, says slackSays) <-chan browsed {
	done := make(chan browsed, 1)

	go func() { done <- browse(opened, says) }()

	return done
}

// browserRecording stands a browser in for the test's runs that writes down
// each address it is handed, in the file whose path it returns, and nothing
// more: no one comes back.
func browserRecording(t *testing.T) string {
	t.Helper()

	return browserExiting(t, 0)
}

// browserExiting is browserRecording exiting with status.
func browserExiting(t *testing.T, status int) string {
	t.Helper()

	return browserThen(t, fmt.Sprintf("exit %d\n", status))
}

// browserThen is browserRecording going on to run rest once it has written
// the address down.
func browserThen(t *testing.T, rest string) string {
	t.Helper()

	opened := filepath.Join(t.TempDir(), "opened")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$1\" >> '%s'\n%s", opened, rest)

	for _, name := range []string{"xdg-open", "open"} {
		clitest.WriteExecutable(t, filepath.Join(clitest.ProgramsOf(t), name), script, 0o755)
	}

	return opened
}

// nothingOpened fails the test when the browser recording in opened was
// handed an address.
func nothingOpened(t *testing.T, opened string) {
	t.Helper()

	written, err := os.ReadFile(opened)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the browser was opened at %q (%v), want it never opened", written, err)
	}
}

// browse is a person who opens the first address written to opened, is sent
// on from it, and comes back as says has Slack send them.
func browse(opened string, says slackSays) browsed {
	start, err := firstOpened(opened)
	if err != nil {
		return browsed{failure: err.Error()}
	}

	there, err := visiting(start)
	if err != nil {
		return browsed{opened: start, failure: err.Error()}
	}

	authorize, err := url.Parse(there.location)
	if err != nil {
		return browsed{opened: start, failure: "the start address sent the browser nowhere: " + err.Error()}
	}

	query := authorize.Query()

	back, err := visiting(query.Get("redirect_uri") + "?" + says(query).Encode())
	if err != nil {
		return browsed{opened: start, authorize: query, failure: err.Error()}
	}

	return browsed{opened: start, authorize: query, back: back}
}

// firstOpened is the first address written to opened, once there is one.
func firstOpened(opened string) (string, error) {
	deadline := time.Now().Add(browserPatience)

	for time.Now().Before(deadline) {
		written, err := os.ReadFile(opened)
		if err == nil && strings.Contains(string(written), "\n") {
			return strings.SplitN(string(written), "\n", 2)[0], nil
		}

		time.Sleep(10 * time.Millisecond)
	}

	return "", errNeverOpened
}

// visiting is what address answered, followed no further.
func visiting(address string) (visit, error) {
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil}, Timeout: browserPatience,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, address, nil)
	if err != nil {
		return visit{}, fmt.Errorf("asking for %s: %w", address, err)
	}

	response, err := client.Do(request)
	if err != nil {
		return visit{}, fmt.Errorf("asking for %s: %w", address, err)
	}
	defer func() { _ = response.Body.Close() }()

	page, err := io.ReadAll(response.Body)
	if err != nil {
		return visit{}, fmt.Errorf("reading %s: %w", address, err)
	}

	return visit{status: response.StatusCode, page: string(page), location: response.Header.Get("Location")}, nil
}

// awaitBrowsed is what the person did, failing the test where they could not.
func awaitBrowsed(t *testing.T, done <-chan browsed) browsed {
	t.Helper()

	select {
	case person := <-done:
		if person.failure != "" {
			t.Fatalf("the person could not log in through the browser: %s", person.failure)
		}

		return person
	case <-time.After(2 * browserPatience):
		t.Fatal("the person never finished with the browser")

		return browsed{}
	}
}

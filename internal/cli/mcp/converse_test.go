// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcp_test

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// initialize is a client's first request, and initialized what it says once
// it is answered.
const (
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
		`"capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`
	initialized = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	listTools   = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
)

// message is one JSON-RPC message the server wrote.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
}

// lines hands each line written to it on, as it is written.
type lines struct {
	lock    sync.Mutex
	partial bytes.Buffer
	each    chan string
}

// Write keeps written, handing on each line it completes.
func (l *lines) Write(written []byte) (int, error) {
	l.lock.Lock()
	defer l.lock.Unlock()

	l.partial.Write(written)

	for {
		line, err := l.partial.ReadString('\n')
		if err != nil {
			l.partial.WriteString(line)

			return len(written), nil
		}

		l.each <- line
	}
}

// converse runs workflow mcp with args in a repository of its own, writing
// each of requests on its standard input and, for one with an id, waiting for
// an answer before the next, then ending the input.
func converse(t *testing.T, requests []string, args ...string) (clitest.Streams, error) {
	t.Helper()

	return converseIn(t, clitest.GithubRepo(t, "feat/PROJ-7-redact"), requests, args...)
}

// converseIn is converse in repo.
func converseIn(t *testing.T, repo string, requests []string, args ...string) (clitest.Streams, error) {
	t.Helper()

	return converseAt(t, clitest.Place{Dir: repo, Home: clitest.Home(t)}, requests, args...)
}

// converseAt is converse where the test chose, its input and output the
// conversation's.
func converseAt(t *testing.T, where clitest.Place, requests []string, args ...string) (clitest.Streams, error) {
	t.Helper()

	input, toServer := io.Pipe()
	answers := &lines{each: make(chan string, len(requests)+1)}
	where.Input, where.Output = input, answers

	go func() {
		defer func() { _ = toServer.Close() }()

		for _, request := range requests {
			_, err := io.WriteString(toServer, request+"\n")
			if err != nil || !strings.Contains(request, `"id"`) {
				continue
			}

			select {
			case <-answers.each:
			case <-t.Context().Done():
				return
			}
		}
	}()

	return clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), append([]string{"mcp"}, args...)...)
}

// messages are the lines of stdout, each read as a JSON-RPC message, failing
// the test on any line that is not one.
func messages(t *testing.T, stdout string) []message {
	t.Helper()

	var read []message

	for line := range strings.Lines(stdout) {
		var each message

		err := json.Unmarshal([]byte(line), &each)
		if err != nil || each.JSONRPC != "2.0" {
			t.Errorf("stdout carried %q, which is no JSON-RPC message (%v)", line, err)

			continue
		}

		read = append(read, each)
	}

	return read
}

// answerTo is the result of the request numbered id among read, or nothing.
func answerTo(read []message, id int) json.RawMessage {
	for _, each := range read {
		if each.ID == id {
			return each.Result
		}
	}

	return nil
}

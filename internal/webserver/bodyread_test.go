// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/webserver"
)

// servedOverPipe serves handler over one in-memory connection until the
// test ends, and is the client's end of it.
func servedOverPipe(t *testing.T, handler http.Handler) net.Conn {
	t.Helper()

	served, client := net.Pipe()
	listener := &pipeListener{served: served, closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- webserver.Serve(ctx, listener, handler) }()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	return client
}

// ask writes request to client whole, failing the test where it cannot.
func ask(t *testing.T, client net.Conn, request string) {
	t.Helper()

	_, err := io.WriteString(client, request)
	if err != nil {
		t.Fatalf("asking: %v", err)
	}
}

// keptItsContext answers 204 once longerThanAnyIdle has passed with the
// request's context still alive, and 503 where it ended first: a handler
// that runs long, as the event stream and a run's output do.
func keptItsContext(writer http.ResponseWriter, request *http.Request) {
	_, _ = io.Copy(io.Discard, request.Body)

	select {
	case <-time.After(longerThanAnyIdle):
		writer.WriteHeader(http.StatusNoContent)
	case <-request.Context().Done():
		writer.WriteHeader(http.StatusServiceUnavailable)
	}
}

// A request whose body never comes, to a handler that answers without
// reading it, as the guard answers one with no session, is answered and
// closed in time, so no one can hold a descriptor with a body promised and
// never sent.
func TestServeClosesARequestWhoseBodyNeverArrives(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		client := servedOverPipe(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		ask(t, client, "POST /api/config HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 100\r\n\r\n")
		reader := bufio.NewReader(client)

		// Act
		_ = client.SetReadDeadline(time.Now().Add(longerThanAnyIdle))
		response, err := http.ReadResponse(reader, nil)
		// Assert
		if err != nil {
			t.Fatalf("reading the answer after %v: %v, want an answer", longerThanAnyIdle, err)
		}

		_ = response.Body.Close()

		_, err = reader.ReadByte()
		if !errors.Is(err, io.EOF) {
			t.Errorf("reading on after the answer = %v, want the connection closed by the server", err)
		}
	})
}

// A request with no body runs as long as its handler does, as the event
// stream does: nothing bounds it but the server's own lifetime.
func TestServeKeepsTheContextOfALongRequestWithNoBody(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		client := servedOverPipe(t, http.HandlerFunc(keptItsContext))

		// Act
		ask(t, client, "GET /api/events HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")

		// Assert
		wantAnswered(t, client, http.StatusNoContent)
	})
}

// A request whose body has all come, in parts, runs as long as its handler
// does, as a run started from the page does.
func TestServeKeepsTheContextOfALongRequestOnceItsBodyIsRead(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		client := servedOverPipe(t, http.HandlerFunc(keptItsContext))
		ask(t, client, "POST /api/runs HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 4\r\n\r\n")
		ask(t, client, "{}")

		// Act
		ask(t, client, "{}")

		// Assert
		wantAnswered(t, client, http.StatusNoContent)
	})
}

// wantAnswered reads the answer on client, failing the test unless it has
// status.
func wantAnswered(t *testing.T, client net.Conn, status int) {
	t.Helper()

	_ = client.SetReadDeadline(time.Now().Add(2 * longerThanAnyIdle))

	response, err := http.ReadResponse(bufio.NewReader(client), nil)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}

	_ = response.Body.Close()

	if response.StatusCode != status {
		t.Errorf("answered %d, want %d", response.StatusCode, status)
	}
}

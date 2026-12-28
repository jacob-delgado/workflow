// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/webserver"
)

// stopWithin is how long a server is given to stop once its run ends.
const stopWithin = 5 * time.Second

// listenOnSocket is a Unix socket in a directory of the test's with a short
// path, since a socket's path is bounded, to 104 bytes on macOS; closed with
// the test.
func listenOnSocket(t *testing.T) (net.Listener, string) {
	t.Helper()

	//nolint:usetesting // t.TempDir's path, named for the test, runs past a socket's bound on macOS
	dir, err := os.MkdirTemp("", "ws")
	if err != nil {
		t.Fatalf("making a directory: %v", err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	path := filepath.Join(dir, "web.sock")

	socket, err := new(net.ListenConfig).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatalf("listening on a socket: %v", err)
	}

	t.Cleanup(func() { _ = socket.Close() })

	return socket, path
}

// answering is a handler that answers every request 204.
func answering() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

// statusOver is the status a GET sent to the server through dial answers.
func statusOver(t *testing.T, dial func(context.Context, string, string) (net.Conn, error)) int {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/", nil)
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}

	response, err := (&http.Client{Transport: &http.Transport{DialContext: dial}}).Do(request)
	if err != nil {
		t.Fatalf("asking: %v", err)
	}

	_ = response.Body.Close()

	return response.StatusCode
}

func TestServeBesideAnswersOnTheSocketAndThePortUntilItsRunEnds(t *testing.T) {
	t.Parallel()

	// Arrange
	ctx, cancel := context.WithCancel(t.Context())
	listener := listen(t)
	socket, path := listenOnSocket(t)
	done := make(chan error, 1)

	go func() { done <- webserver.ServeBeside(ctx, listener, socket, answering()) }()

	// Act
	overPort := statusOver(t, func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", listener.Addr().String())
	})
	overSocket := statusOver(t, func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", path)
	})

	cancel()

	// Assert
	if overPort != http.StatusNoContent || overSocket != http.StatusNoContent {
		t.Errorf("answered %d on the port and %d on the socket, want 204 on both", overPort, overSocket)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("ServeBeside returned %v, want nil on a clean shutdown", err)
		}
	case <-time.After(stopWithin):
		t.Fatal("ServeBeside did not stop when its run ended")
	}
}

func TestServeBesideStopsThePortWhenTheSocketFails(t *testing.T) {
	t.Parallel()

	// Arrange
	listener := listen(t)
	socket, _ := listenOnSocket(t)
	_ = socket.Close()

	// Act
	err := webserver.ServeBeside(t.Context(), listener, socket, answering())

	// Assert
	if err == nil {
		t.Error("ServeBeside returned nil, want the closed socket's failure")
	}
}

func TestServeBesideWithNoSocketServesThePortAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	listener := listen(t)
	_ = listener.Close()

	// Act
	err := webserver.ServeBeside(t.Context(), listener, nil, answering())

	// Assert
	if err == nil {
		t.Error("ServeBeside returned nil, want the closed listener's failure")
	}
}

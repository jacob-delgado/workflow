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
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/webserver"
)

// errListenerClosed is what pipeListener's Accept answers once it is closed.
var errListenerClosed = errors.New("the listener is closed")

// pipeListener hands Serve one end of an in-memory connection, then blocks
// until it is closed, so a test on a fake clock can hold the other end.
type pipeListener struct {
	served    net.Conn
	handed    bool
	closed    chan struct{}
	closeOnce sync.Once
}

var _ net.Listener = (*pipeListener)(nil)

// Accept hands over the served end once, then waits for Close.
func (l *pipeListener) Accept() (net.Conn, error) {
	if !l.handed {
		l.handed = true

		return l.served, nil
	}

	<-l.closed

	return nil, errListenerClosed
}

// Close ends every Accept waiting.
func (l *pipeListener) Close() error {
	l.closeOnce.Do(func() { close(l.closed) })

	return nil
}

// Addr is the served end's own.
func (l *pipeListener) Addr() net.Addr { return l.served.LocalAddr() }

// longerThanAnyIdle is longer than a connection kept open between requests
// is left alone, and shorter than forever.
const longerThanAnyIdle = 10 * time.Minute

// A connection kept open after an answer, which never asks again, is closed
// in time, so no one can hold the server's descriptors with idle ones.
func TestServeClosesAConnectionLeftIdleAfterAnAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		served, client := net.Pipe()
		listener := &pipeListener{served: served, closed: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		done := make(chan error, 1)

		go func() { done <- webserver.Serve(ctx, listener, handler) }()

		t.Cleanup(func() {
			cancel()
			<-done
		})

		_, err := io.WriteString(client, "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		if err != nil {
			t.Fatalf("asking: %v", err)
		}

		reader := bufio.NewReader(client)

		response, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatalf("reading the answer: %v", err)
		}

		_ = response.Body.Close()

		// Act
		_ = client.SetReadDeadline(time.Now().Add(longerThanAnyIdle))
		_, err = reader.ReadByte()

		// Assert
		if !errors.Is(err, io.EOF) {
			t.Errorf("reading the idle connection after %v = %v, want it closed by the server", longerThanAnyIdle, err)
		}
	})
}

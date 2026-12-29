// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/handover"
	"github.com/jacob-delgado/workflow/internal/webserver"
)

// anyLoopbackPort is the loopback address on any free port, so a test never
// meets a workflow already serving there.
const anyLoopbackPort = "127.0.0.1:0"

// shortDir is a directory to hand over in with a short path, in one of the
// test's own that only its user may write: a Unix socket's path is bounded,
// to 104 bytes on macOS, and a test's own temporary directory there runs
// long.
func shortDir(t *testing.T) string {
	t.Helper()

	//nolint:usetesting // t.TempDir's path, named for the test, runs past a socket's bound on macOS
	dir, err := os.MkdirTemp("", "wf")
	if err != nil {
		t.Fatalf("making a directory: %v", err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return filepath.Join(dir, "workflow")
}

// overSocket is a client that reaches the server on the socket at path
// whatever address a request names, as curl --unix-socket does.
func overSocket(path string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", path)
		},
	}}
}

// healthOverSocket reads the health on the socket at path, presenting
// authorization when it is not empty, and answers the status.
func healthOverSocket(t *testing.T, path, authorization string) int {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/api/health", nil)
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}

	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}

	response, err := overSocket(path).Do(request)
	if err != nil {
		t.Fatalf("asking over the socket: %v", err)
	}

	_ = response.Body.Close()

	return response.StatusCode
}

func TestTheWebServerAnswersOverItsSocketOnlyWithASession(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := shortDir(t)
	where := cli.WebAt{Addr: anyLoopbackPort, Socket: true, Dir: func() (string, error) { return dir, nil }}

	ctx, cancel := context.WithCancel(t.Context())
	notes := &sharedNotes{}
	done := make(chan error, 1)

	go func() {
		done <- cli.WebServerAt(where)(ctx, config.Default(), webserver.Deps{}, webserver.Info{}, notes)
	}()

	served := servingAt(t, notes, done)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(served.base, "http://"))
	socket := filepath.Join(dir, fmt.Sprintf("web-%s.sock", port))

	// Act
	bare := healthOverSocket(t, socket, "")
	presented := healthOverSocket(t, socket, served.authorization)

	cancel()

	err := <-done

	// Assert
	if bare != http.StatusUnauthorized || presented != http.StatusOK {
		t.Errorf("over the socket: %d with no session and %d with the run's, want 401 and 200", bare, presented)
	}

	if !strings.Contains(notes.String(), socket) {
		t.Errorf("the web server said %q, want the socket named", notes.String())
	}

	_, statErr := os.Stat(socket)
	if err != nil || !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("stopped with %v, the socket %v; want a clean stop and the socket gone", err, statErr)
	}
}

func TestTheWebServerWithNowhereForItsSocketSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	at := cli.WebAt{Addr: anyLoopbackPort, Socket: true, Dir: func() (string, error) { return "", errNowhere }}

	// Act
	err := cli.WebServerAt(at)(t.Context(), config.Default(), webserver.Deps{}, webserver.Info{}, &sharedNotes{})

	// Assert
	if !errors.Is(err, errNowhere) {
		t.Errorf("err = %v, want the reason there is nowhere for the socket", err)
	}
}

// errNowhere is a directory for the socket that cannot be named.
var errNowhere = errors.New("nowhere")

func TestTheSocketFlagWithoutTheWebFlagIsAMistakeInTheCall(t *testing.T) {
	t.Parallel()

	// Act
	ran := runRoot(t, t.TempDir(), "--socket")

	// Assert
	if got := cli.ExitStatus(ran.err); got != 2 || !strings.Contains(fmt.Sprint(ran.err), webFlag) {
		t.Errorf("workflow --socket = %v, exit %d; want exit 2 and --web named", ran.err, got)
	}

	if ran.interfaces != 0 || ran.servers != 0 {
		t.Errorf("workflow --socket opened %d interfaces and %d servers, want neither", ran.interfaces, ran.servers)
	}
}

func TestTheSocketFlagAsksTheWebServerForASocket(t *testing.T) {
	t.Parallel()

	// Act
	ran := runRoot(t, t.TempDir(), webFlag, "--socket")

	// Assert
	if ran.err != nil || ran.servers != 1 || !ran.at.Socket || ran.at.Dir == nil {
		t.Errorf("workflow --web --socket = %v, served %d times at %+v; want it served once with a socket",
			ran.err, ran.servers, ran.at)
	}
}

func TestTheWebServerHandsOverWhereItsEnvironmentSays(t *testing.T) {
	t.Parallel()

	for name, runtimeDir := range map[string]string{"a runtime directory": "/run/user/1000", "none": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			home := clitest.Home(t)
			ran := rootRun{env: clitest.EnvironmentFor(t, clitest.Place{Dir: t.TempDir(), Home: home})}
			ran.env.Process.Getenv = func(variable string) string {
				if variable == "XDG_RUNTIME_DIR" {
					return runtimeDir
				}

				return ""
			}

			_, _, ran.err = executeRootIn(t, ran.env, ran.runInterface, ran.serveWebAt, webFlag)

			// Act
			dir, err := ran.at.Dir()

			// Assert
			want, wantErr := handover.Dir(runtime.GOOS, home, func(string) (string, bool) {
				return runtimeDir, runtimeDir != ""
			})
			if ran.err != nil || dir != want || !errors.Is(err, wantErr) {
				t.Errorf("Dir = %q, %v; want %q, %v", dir, err, want, wantErr)
			}
		})
	}
}

func TestTheWebServerWhoseSocketCannotBeMadeSaysWhyAndServesNothing(t *testing.T) {
	t.Parallel()

	blocked := filepath.Join(filepath.Dir(shortDir(t)), "a-file")

	err := os.WriteFile(blocked, nil, 0o600)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	cases := map[string]string{
		// A directory cannot be made under a file.
		"no directory for it": filepath.Join(blocked, "workflow"),
		// A socket's path is bounded, to 108 bytes on Linux and 104 on
		// macOS, so a directory this deep has no room for one.
		"no room for its path": filepath.Join(filepath.Dir(shortDir(t)), strings.Repeat("d", 120)),
	}

	for name, dir := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			where := cli.WebAt{Addr: anyLoopbackPort, Socket: true, Dir: func() (string, error) { return dir, nil }}
			notes := &sharedNotes{}

			// Act
			err := cli.WebServerAt(where)(t.Context(), config.Default(), webserver.Deps{}, webserver.Info{}, notes)

			// Assert
			if err == nil || !strings.Contains(err.Error(), "on a socket") || notes.String() != "" {
				t.Errorf("err = %v, said %q; want it refused on the socket, saying nothing of serving", err, notes)
			}
		})
	}
}

func TestAWebServerThatCannotBeBuiltLeavesNoSocket(t *testing.T) {
	t.Parallel()

	// Arrange
	// The configuration's path is a directory, so its revision cannot be read.
	cfg := config.Default()
	cfg.Path = t.TempDir()
	dir := shortDir(t)
	where := cli.WebAt{Addr: anyLoopbackPort, Socket: true, Dir: func() (string, error) { return dir, nil }}

	// Act
	err := cli.WebServerAt(where)(t.Context(), cfg, webserver.Deps{}, webserver.Info{}, &sharedNotes{})

	// Assert
	left, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
	if err == nil || !strings.Contains(err.Error(), "building the web server") || len(left) != 0 {
		t.Errorf("err = %v, sockets left %q; want it not built, and none left", err, left)
	}
}

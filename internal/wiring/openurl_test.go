// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// The OpenURL seam hands a check's address to the platform's own browser
// opener, but only a web address: a value a program could read as a flag, or one
// naming a local file, is refused before any opener runs, and an opener that
// fails is reported. BrowserCommand names
// that opener for each platform, with the URL as one argument of its own.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// recordingOpeners installs a stand-in for every platform browser opener —
// open and xdg-open — on PATH, each recording the arguments it was
// handed, and returns the path they record to. Whichever opener this platform
// reaches, the test can then see what OpenURL passed it.
func recordingOpeners(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	record := filepath.Join(dir, "opened")

	installOpeners(t, dir, "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \""+record+"\"\n")

	return record
}

// installOpeners puts script on PATH as every platform browser opener, in dir.
func installOpeners(t *testing.T, dir, script string) {
	t.Helper()

	for _, name := range []string{"open", "xdg-open"} {
		write(t, filepath.Join(dir, name), script, 0o755)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestOpenURLOpensOnlyWebAddresses(t *testing.T) {
	cases := map[string]struct {
		raw string
		ok  bool
	}{
		"http":       {raw: "http://ci.example.com/checks/42", ok: true},
		"https":      {raw: "https://ci.example.com/checks/42", ok: true},
		"flag":       {raw: "-rf", ok: false},
		"file":       {raw: "file:///etc/passwd", ok: false},
		"javascript": {raw: "javascript:alert(1)", ok: false},
		"empty":      {raw: "", ok: false},
		"malformed":  {raw: "https://ci.example.com/checks/%zz", ok: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			record := recordingOpeners(t)
			open := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).OpenURL

			// Act
			err := open(t.Context(), tt.raw)

			// Assert
			opened, _ := os.ReadFile(record)

			if tt.ok && (err != nil || !strings.Contains(string(opened), tt.raw)) {
				t.Errorf("OpenURL(%q) = %v, opener saw %q; want it opened with the URL", tt.raw, err, opened)
			}

			if !tt.ok && (err == nil || !strings.Contains(err.Error(), "non-http(s)") || len(opened) != 0) {
				t.Errorf("OpenURL(%q) = %v, opener saw %q; want it refused and nothing run", tt.raw, err, opened)
			}
		})
	}
}

func TestOpenURLReportsAnOpenerThatFails(t *testing.T) {
	// Arrange
	// The platform's opener runs, and fails, as one with no browser to hand
	// the address to does.
	const checkURL = "https://ci.example.com/checks/42"

	installOpeners(t, t.TempDir(), "#!/bin/sh\necho 'no browser here' >&2\nexit 1\n")

	open := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).OpenURL

	// Act
	err := open(t.Context(), checkURL)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "opening "+checkURL) {
		t.Errorf("OpenURL(%q) = %v, want the opener's failure, naming the address", checkURL, err)
	}
}

func TestOpenURLReportsNoOpenerToRun(t *testing.T) {
	// Arrange
	const checkURL = "https://ci.example.com/checks/42"

	t.Setenv("PATH", t.TempDir())

	open := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).OpenURL

	// Act
	err := open(t.Context(), checkURL)

	// Assert
	if !errors.Is(err, proc.ErrNotFound) || !strings.Contains(err.Error(), "opening "+checkURL) {
		t.Errorf("OpenURL(%q) = %v, want no opener found, naming the address", checkURL, err)
	}
}

func TestOpenURLReturnsWhileWhatTheOpenerStartedRunsOn(t *testing.T) {
	cases := map[string]string{
		// gio and xdg-open hand the address to a browser they start, which
		// keeps the output the opener was given open for as long as it runs.
		"a browser left running": "sleep 20 &\nexit 0\n",
		// xdg-open's generic mode runs $BROWSER in the foreground, so the
		// opener itself runs for as long as the browser does.
		"an opener that stays": "exec sleep 20\n",
	}

	for name, rest := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()
			record := filepath.Join(dir, "opened")
			installOpeners(t, dir, "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \""+record+"\"\n"+rest)

			open := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).OpenURL
			started := time.Now()

			// Act
			err := open(t.Context(), "https://ci.example.com/checks/42")

			// Assert
			opened, _ := os.ReadFile(record)

			if err != nil || time.Since(started) > 5*time.Second || len(opened) == 0 {
				t.Errorf("OpenURL = %v after %v, opener saw %q; want it opened and returned at once",
					err, time.Since(started), opened)
			}
		})
	}
}

func TestBrowserCommandRunsEachPlatformsOwnOpener(t *testing.T) {
	const checkURL = "https://ci.example.com/checks/42"

	cases := map[string]struct {
		goos string
		want proc.Command
	}{
		"darwin": {goos: "darwin", want: proc.Command{Name: "open", Args: []string{checkURL}}},
		"linux":  {goos: "linux", want: proc.Command{Name: "xdg-open", Args: []string{checkURL}}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			got := wiring.BrowserCommand(tt.goos, checkURL)

			// Assert
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("BrowserCommand(%q, %q) = %+v, want %+v", tt.goos, checkURL, got, tt.want)
			}
		})
	}
}

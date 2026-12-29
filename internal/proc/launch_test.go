// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package proc_test

// Launch starts a program that hands work on, a browser opener, and waits only
// for it to fail: one still running a moment on, or one that left something
// running with its output, is launched, and the call returns.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// launchPatience is how long a Launch may take and still count as having
// returned at once: well past its one-second settle, well short of the twenty
// seconds the programs it leaves running sleep.
const launchPatience = 5 * time.Second

// launching is a shell script running body, as a Command, which writes to
// a file beside it once it has started.
func launching(t *testing.T, body string) (proc.Command, string) {
	t.Helper()

	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	path := filepath.Join(dir, "opener")

	err := os.WriteFile(path, []byte("#!/bin/sh\n: > '"+started+"'\n"+body), 0o700)
	if err != nil {
		t.Fatalf("writing the opener: %v", err)
	}

	return proc.Command{Name: "opener", Path: path}, started
}

func TestLaunchReturnsOnceTheProgramHasLaunched(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"one that exits":                   "exit 0\n",
		"one that stays":                   "exec sleep 20\n",
		"one that leaves its output open":  "sleep 20 &\nexit 0\n",
		"one that leaves its error open":   "sleep 20 >&2 &\nexit 0\n",
		"one that waits on its input ends": "cat\n",
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			program, started := launching(t, body)
			begun := time.Now()

			// Act
			err := proc.Launch(t.Context(), program)

			// Assert
			_, statErr := os.Stat(started)

			if err != nil || statErr != nil || time.Since(begun) > launchPatience {
				t.Errorf("Launch = %v after %v (started: %v), want it launched and returned at once",
					err, time.Since(begun), statErr)
			}
		})
	}
}

func TestLaunchReportsAProgramThatFailsAtOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	program, _ := launching(t, "echo 'no browser here' >&2\nexit 3\n")

	// Act
	err := proc.Launch(t.Context(), program)

	// Assert
	code, _, exited := proc.Failure(err)
	if !exited || code != 3 {
		t.Errorf("Launch = %v, want the opener's exit status 3", err)
	}
}

func TestLaunchReportsAProgramASignalEnds(t *testing.T) {
	t.Parallel()

	// Arrange
	program, _ := launching(t, "kill -9 $$\n")

	// Act
	err := proc.Launch(t.Context(), program)

	// Assert
	if _, _, exited := proc.Failure(err); err == nil || exited {
		t.Errorf("Launch = %v, want the signal reported, as no exit status", err)
	}
}

func TestLaunchReportsAProgramNotOnPath(t *testing.T) {
	t.Parallel()

	// Act
	err := proc.Launch(t.Context(), proc.Command{Name: "workflow-no-such-opener"})

	// Assert
	if !errors.Is(err, proc.ErrNotFound) {
		t.Errorf("Launch = %v, want ErrNotFound", err)
	}
}

func TestLaunchReportsAProgramThatCannotStart(t *testing.T) {
	t.Parallel()

	// Arrange
	// Found, but not executable.
	path := filepath.Join(t.TempDir(), "opener")

	err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o600)
	if err != nil {
		t.Fatalf("writing the opener: %v", err)
	}

	// Act
	err = proc.Launch(t.Context(), proc.Command{Name: "opener", Path: path})

	// Assert
	if err == nil || errors.Is(err, proc.ErrNotFound) {
		t.Errorf("Launch = %v, want the start's own failure", err)
	}
}

func TestLaunchEndsWithItsContextAndLeavesTheProgramRunning(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	later := filepath.Join(dir, "later")
	program, _ := launching(t, "sleep 1.5\n: > '"+later+"'\n")

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	// Act
	err := proc.Launch(ctx, program)

	// Assert
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Launch = %v, want the context's end", err)
	}

	deadline := time.Now().Add(launchPatience)
	for time.Now().Before(deadline) {
		_, statErr := os.Stat(later)
		if statErr == nil {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}

	t.Error("the program was stopped with the context, want it left running to its end")
}

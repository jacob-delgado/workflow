// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package proc_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// outputBound is the most these tests' captures keep of what a program
// writes.
const outputBound = 1024

func TestCaptureBoundedStopsAProgramOnceItWritesPastItsBound(t *testing.T) {
	t.Parallel()

	// Arrange
	// The program holds its output open after writing too much: a capture
	// that waited for it to end would wait out the sleep.
	start := time.Now()
	bounds := proc.Bounds{Time: time.Minute, Output: outputBound}

	// Act
	output, err := proc.CaptureBounded(t.Context(), bounds, script("head -c 4096 /dev/zero; exec sleep 30"), nil)

	// Assert
	if !errors.Is(err, proc.ErrOutputTooLarge) || output != nil {
		t.Errorf("CaptureBounded = %d bytes, %v; want none, %v", len(output), err, proc.ErrOutputTooLarge)
	}

	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("CaptureBounded took %s, want the program stopped once it wrote past its bound", elapsed)
	}
}

// A process the program left behind holds its output open after the
// program is stopped: the capture stops reading, which ends it.
func TestCaptureBoundedEndsThoughAProcessLeftBehindHoldsTheOutput(t *testing.T) {
	t.Parallel()

	// Arrange
	start := time.Now()
	bounds := proc.Bounds{Time: time.Minute, Output: outputBound}

	// Act
	_, err := proc.CaptureBounded(t.Context(), bounds,
		script("(head -c 4096 /dev/zero; exec sleep 30) & wait"), nil)

	// Assert
	if !errors.Is(err, proc.ErrOutputTooLarge) {
		t.Errorf("CaptureBounded = %v, want %v", err, proc.ErrOutputTooLarge)
	}

	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("CaptureBounded took %s, want it ended with the output it stopped reading", elapsed)
	}
}

func TestCaptureBoundedReturnsOutputThatFillsItsBound(t *testing.T) {
	t.Parallel()

	// Arrange
	bounds := proc.Bounds{Output: outputBound}

	// Act
	output, err := proc.CaptureBounded(t.Context(), bounds, script("head -c 1024 /dev/zero"), nil)

	// Assert
	if err != nil || len(output) != outputBound {
		t.Errorf("CaptureBounded = %d bytes, %v; want all %d, no error", len(output), err, outputBound)
	}
}

func TestCaptureBoundedKeepsNoMoreOfStandardErrorThanItsBound(t *testing.T) {
	t.Parallel()

	// Arrange
	bounds := proc.Bounds{Output: outputBound}

	// Act
	_, err := proc.CaptureBounded(t.Context(), bounds, script("head -c 4096 /dev/zero | tr '\\0' x >&2; exit 3"), nil)

	// Assert
	code, reason, exited := proc.Failure(err)
	if !exited || code != 3 || !strings.HasPrefix(reason, "xxx") || len(reason) > outputBound {
		t.Errorf("CaptureBounded = exit %d with %d bytes of reason, %v; want exit 3, at most %d bytes",
			code, len(reason), err, outputBound)
	}
}

func TestCaptureBoundedKeepsAllOfStandardErrorWithinItsBound(t *testing.T) {
	t.Parallel()

	// Arrange
	bounds := proc.Bounds{Output: outputBound}
	program := script("printf 'the reason' >&2; printf ', whole' >&2; exit 3")

	// Act
	_, err := proc.CaptureBounded(t.Context(), bounds, program, nil)

	// Assert
	code, reason, exited := proc.Failure(err)
	if !exited || code != 3 || reason != "the reason, whole" {
		t.Errorf("CaptureBounded = exit %d with reason %q, %v; want exit 3, %q", code, reason, err, "the reason, whole")
	}
}

func TestCaptureBoundedStopsAProgramAtItsTimeBound(t *testing.T) {
	t.Parallel()

	// Arrange
	bounds := proc.Bounds{Time: 50 * time.Millisecond, Output: outputBound}

	// Act
	_, err := proc.CaptureBounded(t.Context(), bounds, script("exec sleep 5"), nil)

	// Assert
	if !errors.Is(err, proc.ErrTimedOut) {
		t.Errorf("CaptureBounded = %v, want %v", err, proc.ErrTimedOut)
	}
}

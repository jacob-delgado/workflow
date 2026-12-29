// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package ttymode_test

import (
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/jacob-delgado/workflow/internal/ptytest"
	"github.com/jacob-delgado/workflow/internal/ttymode"
)

// typeKeys types keys at the terminal typing types into.
func typeKeys(t *testing.T, typing *os.File, keys string) {
	t.Helper()

	_, err := typing.WriteString(keys)
	if err != nil {
		t.Fatalf("typing %q: %v", keys, err)
	}
}

// readLine is the next line the terminal hands a read.
func readLine(t *testing.T, terminal *os.File) string {
	t.Helper()

	line := make([]byte, 256)

	read, err := terminal.Read(line)
	if err != nil {
		t.Fatalf("reading the terminal: %v", err)
	}

	return string(line[:read])
}

// shownUntil is what the terminal showed, read until it has shown text.
func shownUntil(t *testing.T, typing *os.File, text string) string {
	t.Helper()

	var shown strings.Builder

	for !strings.Contains(shown.String(), text) {
		shown.WriteString(readLine(t, typing))
	}

	return shown.String()
}

// held is terminal held as hold holds it, failing the test if it cannot be.
func held(t *testing.T, hold func(*os.File) (ttymode.Held, error), terminal *os.File) ttymode.Held {
	t.Helper()

	mode, err := hold(terminal)
	if err != nil {
		t.Fatalf("holding the terminal: %v", err)
	}

	return mode
}

// restore puts the terminal held back, failing the test if it cannot.
func restore(t *testing.T, mode ttymode.Held) {
	t.Helper()

	err := mode.Restore()
	if err != nil {
		t.Fatalf("restoring the terminal: %v", err)
	}
}

func TestShownHandsTheReadALineCtrlCEnds(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)
	mode := held(t, ttymode.Shown, terminal)

	t.Cleanup(func() { _ = mode.Restore() })

	// Act
	typeKeys(t, typing, "half"+string(rune(ttymode.CtrlC)))

	// Assert
	if line := readLine(t, terminal); line != "half\x03" {
		t.Errorf("the read was handed %q, want the line Ctrl+C ended, Ctrl+C last", line)
	}
}

func TestHeldKeepsTheTerminalsOtherSignalKeysSignals(t *testing.T) {
	t.Parallel()

	holds := map[string]func(*os.File) (ttymode.Held, error){"shown": ttymode.Shown, "hidden": ttymode.Hidden}
	keys := map[string]string{"Ctrl+Z": "\x1a", "Ctrl+\\": "\x1c"}

	for holdName, hold := range holds {
		for keyName, key := range keys {
			t.Run(holdName+" "+keyName, func(t *testing.T) {
				t.Parallel()

				// Arrange
				typing, terminal := ptytest.Open(t)
				mode := held(t, hold, terminal)

				t.Cleanup(func() { _ = mode.Restore() })

				// Act
				typeKeys(t, typing, "half"+key+"whole\r")

				// Assert
				if line := readLine(t, terminal); line != "whole\n" {
					t.Errorf("the read was handed %q, want %s a signal that discards the line before it, "+
						"not a byte of the answer", line, keyName)
				}
			})
		}
	}
}

func TestShownKeepsTheLineTheTerminalsToEdit(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)
	mode := held(t, ttymode.Shown, terminal)

	t.Cleanup(func() { _ = mode.Restore() })

	// Act
	typeKeys(t, typing, "yex\x7fs\r")

	// Assert
	if line := readLine(t, terminal); line != "yes\n" {
		t.Errorf("the read was handed %q, want the line as Backspace left it, ended by Enter", line)
	}
}

func TestHiddenEchoesNothingTyped(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)
	mode := held(t, ttymode.Hidden, terminal)

	typeKeys(t, typing, "s3cret\r")

	// Act
	line := readLine(t, terminal)

	// Assert
	restore(t, mode)
	typeKeys(t, typing, "shown\r")

	if shown := shownUntil(t, typing, "shown"); line != "s3cret\n" || strings.Contains(shown, "s3cret") {
		t.Errorf("read %q, and the terminal showed %q; want the line read and none of it shown", line, shown)
	}
}

func TestRestorePutsBackTheModeFound(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)
	mode := held(t, ttymode.Shown, terminal)

	// Act
	err := mode.Restore()
	// Assert
	if err != nil {
		t.Fatalf("restoring the terminal: %v", err)
	}

	// With Ctrl+C the terminal's interrupt again, it discards the line it
	// ends rather than ending it.
	typeKeys(t, typing, "half"+string(rune(ttymode.CtrlC))+"whole\r")

	if line := readLine(t, terminal); line != "whole\n" {
		t.Errorf("after Restore the read was handed %q, want Ctrl+C to discard the line before it", line)
	}
}

func TestHoldingNoTerminalSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("making a pipe: %v", err)
	}

	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})

	// Act
	_, err = ttymode.Shown(reader)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "reading the terminal's mode") {
		t.Errorf("holding a pipe = %v, want the mode that could not be read", err)
	}
}

func TestRestoringATerminalClosedSinceSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	_, terminal := ptytest.Open(t)

	// A terminal of its own to close, as ptytest closes the one it opened.
	again, err := os.OpenFile(terminal.Name(), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("opening the terminal again: %v", err)
	}

	mode := held(t, ttymode.Hidden, again)

	err = again.Close()
	if err != nil {
		t.Fatalf("closing the terminal: %v", err)
	}

	// Act
	err = mode.Restore()

	// Assert
	if err == nil || !strings.Contains(err.Error(), "restoring the terminal's mode") {
		t.Errorf("restoring a closed terminal = %v, want the mode that could not be put back", err)
	}
}

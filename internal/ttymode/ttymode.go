// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

// Package ttymode holds a terminal in the mode a command-line prompt reads
// its answer in, and puts back the mode it found: a line at a time, edited as
// the terminal edits one, with Ctrl+C a key that ends the line rather than a
// signal, so the prompt, which no signal can wake from its read, is the one to
// end the command, and the terminal's other signal keys, Ctrl+Z and Ctrl+\,
// left signals; and, for a hidden answer, nothing typed echoed. It is the
// platform glue alone, in a package of its own, as filelock is.
package ttymode

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"

	"github.com/jacob-delgado/workflow/internal/ttymode/request"
)

// CtrlC is the byte Ctrl+C types, which ends a line read in a held mode as
// Enter does, and comes last in what the read is given.
const CtrlC = 0x03

// Held is a terminal held in a prompt's mode, and the mode it was found in.
type Held struct {
	descriptor int
	found      unix.Termios
}

// Shown holds terminal in the mode a visible answer is read in: a line at a
// time, echoed as the terminal echoes it, ended by Enter or Ctrl+C.
func Shown(terminal *os.File) (Held, error) {
	return hold(terminal, func(*unix.Termios) {})
}

// Hidden holds terminal in the mode a hidden answer is read in: Shown's, with
// nothing typed echoed, and a carriage return read as the newline Enter types
// on a terminal that sends one, as x/term's ReadPassword reads one.
func Hidden(terminal *os.File) (Held, error) {
	return hold(terminal, func(mode *unix.Termios) {
		mode.Lflag &^= unix.ECHO
		mode.Iflag |= unix.ICRNL
	})
}

// hold puts terminal in a prompt's mode, as adjust changes it, and is what it
// found to put back. The line stays the terminal's to edit, Backspace and
// all; Ctrl+C is its interrupt no more, so it reaches the read as a byte,
// while Ctrl+Z still suspends and Ctrl+\ still quits, as they did at
// x/term's ReadPassword, rather than going unseen into a hidden answer; and
// Ctrl+C is the terminal's other end of a line, so the read has it at once.
func hold(terminal *os.File, adjust func(mode *unix.Termios)) (Held, error) {
	descriptor := int(terminal.Fd())

	found, err := unix.IoctlGetTermios(descriptor, request.GetMode)
	if err != nil {
		return Held{}, fmt.Errorf("reading the terminal's mode: %w", err)
	}

	mode := *found
	mode.Lflag |= unix.ICANON
	mode.Cc[unix.VINTR] = request.Off
	mode.Cc[unix.VEOL] = CtrlC
	adjust(&mode)

	err = unix.IoctlSetTermios(descriptor, request.SetMode, &mode)
	if err != nil {
		return Held{}, fmt.Errorf("setting the terminal's mode: %w", err)
	}

	return Held{descriptor: descriptor, found: *found}, nil
}

// Restore puts the terminal back in the mode it was found in.
func (h Held) Restore() error {
	err := unix.IoctlSetTermios(h.descriptor, request.SetMode, &h.found)
	if err != nil {
		return fmt.Errorf("restoring the terminal's mode: %w", err)
	}

	return nil
}

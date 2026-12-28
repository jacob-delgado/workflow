// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
)

// maxValue is the longest value any keychain keeps whole: secret-tool cuts a
// longer one short and says it kept it. security's line is shorter still,
// which its item refuses before it runs.
const maxValue = 8192

// errBadValue is a value no keychain item can keep.
var errBadValue = errors.New("the value cannot be kept")

// readValue is the value to keep, typed at the hidden prompt asking
// question, and refused, as a usage error, when it is empty, holds a line
// break or a NUL byte, or is longer than any keychain keeps. With no terminal
// to type it at, nothing is read: a credential is the person's to give, at a
// terminal, and never one a program pipes in.
func readValue(prompt cmdkit.Prompt, question string) (string, error) {
	typed, err := prompt.Secret(question)
	if errors.Is(err, io.EOF) {
		return "", atATerminal()
	}

	if err != nil {
		return "", err
	}

	return typed, checkValue(typed)
}

// atATerminal is a credential's command run with no terminal to answer it,
// which only the person at one may: no --yes, piped value or answer stands
// in for theirs.
func atATerminal() error {
	return fmt.Errorf("%w; run it at a terminal: a credential is kept or removed by the person at one, "+
		"never by a program", cmdkit.ErrNoTerminal)
}

// checkValue refuses a value no keychain item keeps whole, saying why but
// never quoting it.
func checkValue(value string) error {
	switch {
	case value == "":
		return fmt.Errorf("%w: %w: it is empty", cmdkit.ErrUsage, errBadValue)
	case strings.ContainsAny(value, "\r\n\x00"):
		return fmt.Errorf("%w: %w: it holds a line break or a NUL byte", cmdkit.ErrUsage, errBadValue)
	case len(value) > maxValue:
		return fmt.Errorf("%w: %w: it is longer than the %d bytes a keychain keeps", cmdkit.ErrUsage, errBadValue, maxValue)
	default:
		return nil
	}
}

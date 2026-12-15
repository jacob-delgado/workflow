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

// readValue is the value to keep: typed at the hidden prompt asking question
// where there is a terminal to type it at, or else read from the input to its
// end, one trailing line break dropped. Either way it is refused, as a usage
// error, when it is empty, holds a line break or a NUL byte, or is longer
// than any keychain keeps.
func readValue(prompt cmdkit.Prompt, question string) (string, error) {
	typed, err := prompt.Secret(question)
	if errors.Is(err, io.EOF) {
		typed, err = piped(prompt.Input)
	}

	if err != nil {
		return "", err
	}

	return typed, checkValue(typed)
}

// piped is the input read to its end, past which no value could be kept,
// with one trailing line break, "\n" or "\r\n", dropped. Nil reads as empty.
func piped(input io.Reader) (string, error) {
	if input == nil {
		return "", nil
	}

	// Two bytes past the longest value for its line break, and one more to
	// tell a value too long from one that fits.
	read, err := io.ReadAll(io.LimitReader(input, int64(maxValue+len("\r\n")+1)))
	if err != nil {
		return "", fmt.Errorf("reading the value from the input: %w", err)
	}

	value := string(read)
	if trimmed, cut := strings.CutSuffix(value, "\r\n"); cut {
		return trimmed, nil
	}

	return strings.TrimSuffix(value, "\n"), nil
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

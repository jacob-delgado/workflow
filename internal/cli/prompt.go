// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
)

// TerminalPrompt answers a command's questions from the terminal: a visible
// line, read only where stdin is a terminal, through a reader over stdin
// shared across prompts, so a confirmation is never answered by what a
// script pipes in; a secret read without echo; each prompt printed to
// prompts; and whether a stream is a terminal, by x/term, under the TERM
// getenv reads. main wires it over the process's own stdin and stderr;
// composing in the editor comes from its own package.
func TerminalPrompt(stdin *os.File, prompts io.Writer, getenv func(name string) string) cmdkit.Prompt {
	reader := bufio.NewReader(stdin)

	return cmdkit.Prompt{
		Line:       TerminalOnly(stdin, LineReader(reader, prompts)),
		Secret:     SecretReader(stdin, prompts),
		Input:      reader,
		IsTerminal: func(stream io.Writer) bool { return erasable(stream, getenv) },
	}
}

// erasable reports whether stream is a terminal that can erase a line: a file
// x/term says is one, under any TERM but dumb, which has no erase.
func erasable(stream io.Writer, getenv func(name string) string) bool {
	file, ok := stream.(*os.File)

	return ok && term.IsTerminal(int(file.Fd())) && getenv("TERM") != "dumb"
}

// TerminalOnly is read where input is a terminal, and the end of the input
// where it is none — a pipe, a file — which every question words as how to
// go on without one: what a script pipes in, a "y" among it, answers no
// question asked of a person.
func TerminalOnly(input *os.File, read func(prompt string) (string, error)) func(prompt string) (string, error) {
	return func(prompt string) (string, error) {
		if !term.IsTerminal(int(input.Fd())) {
			return "", io.EOF
		}

		return read(prompt)
	}
}

// LineReader is cmdkit.Prompt.Line over input: it prints each prompt to
// prompts and reads one line from input, without its line ending. A last line
// typed with no newline after it is an answer, not the end of the input; the
// read after it is.
func LineReader(input *bufio.Reader, prompts io.Writer) func(prompt string) (string, error) {
	return func(prompt string) (string, error) {
		fmt.Fprint(prompts, prompt)

		line, err := input.ReadString('\n')
		if errors.Is(err, io.EOF) && line != "" {
			err = nil
		}

		return strings.TrimRight(line, "\r\n"), err
	}
}

// SecretReader is cmdkit.Prompt.Secret over input: it prints each prompt to
// prompts and reads one line from input without echoing it. Input that is no
// terminal — a pipe, a file — has no echo to turn off, and Line's buffered
// reader may already hold what follows its line, so it is answered as the end
// of the input, which every question words as how to go on without one.
func SecretReader(input *os.File, prompts io.Writer) func(prompt string) (string, error) {
	return func(prompt string) (string, error) {
		descriptor := int(input.Fd())
		if !term.IsTerminal(descriptor) {
			return "", io.EOF
		}

		fmt.Fprint(prompts, prompt)

		secret, err := term.ReadPassword(descriptor)

		fmt.Fprintln(prompts)

		if err != nil {
			return "", fmt.Errorf("reading the answer: %w", err)
		}

		return string(secret), nil
	}
}

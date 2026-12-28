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
	"github.com/jacob-delgado/workflow/internal/ttymode"
)

// TerminalPrompt answers a command's questions from the terminal: a visible
// line, read only where stdin is a terminal, through a reader over stdin
// shared across prompts, so a confirmation is never answered by what a
// script pipes in; a secret read without echo; either ended by Ctrl+C typed
// there, which answers cmdkit.ErrInterrupted; each prompt printed to
// prompts; and whether a stream is a terminal, by x/term, under the TERM
// getenv reads. main wires it over the process's own stdin and stderr.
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

// TerminalOnly is read where input is a terminal, held for the read in the
// mode a visible answer is read in (ttymode.Shown), so Ctrl+C typed there
// reaches the read as a key; and the end of the input where it is none — a
// pipe, a file — which every question words as how to go on without one: what
// a script pipes in, a "y" among it, answers no question asked of a person.
func TerminalOnly(input *os.File, read func(prompt string) (string, error)) func(prompt string) (string, error) {
	return heldAs(input, ttymode.Shown, read)
}

// heldAs is read where input is a terminal, held as hold holds it for the
// length of the read and put back as it was found, whatever the read
// answered; and the end of the input where it is none.
func heldAs(
	input *os.File, hold func(terminal *os.File) (ttymode.Held, error), read func(prompt string) (string, error),
) func(prompt string) (string, error) {
	return func(prompt string) (string, error) {
		if !term.IsTerminal(int(input.Fd())) {
			return "", io.EOF
		}

		held, err := hold(input)
		if err != nil {
			return "", fmt.Errorf("reading the answer: %w", err)
		}

		answer, err := read(prompt)

		return answer, errors.Join(err, held.Restore())
	}
}

// LineReader is cmdkit.Prompt.Line over input: it prints each prompt to
// prompts and reads one line from input, without its line ending. A last line
// typed with no newline after it is an answer, not the end of the input; the
// read after it is. A line Ctrl+C ends answers cmdkit.ErrInterrupted, what
// was typed before it dropped, and the line it was typed on ended.
func LineReader(input *bufio.Reader, prompts io.Writer) func(prompt string) (string, error) {
	return func(prompt string) (string, error) {
		fmt.Fprint(prompts, prompt)

		line, err := readLine(input)
		if errors.Is(err, cmdkit.ErrInterrupted) {
			fmt.Fprintln(prompts)

			return "", err
		}

		if errors.Is(err, io.EOF) && line != "" {
			err = nil
		}

		return strings.TrimRight(line, "\r\n"), err
	}
}

// readLine reads input to the end of a line, its newline kept, or of the
// input, and answers cmdkit.ErrInterrupted for a line Ctrl+C ends.
func readLine(input *bufio.Reader) (string, error) {
	var line strings.Builder

	for {
		key, err := input.ReadByte()
		if err != nil {
			return line.String(), err
		}

		if key == ttymode.CtrlC {
			return "", cmdkit.ErrInterrupted
		}

		line.WriteByte(key)

		if key == '\n' {
			return line.String(), nil
		}
	}
}

// SecretReader is cmdkit.Prompt.Secret over input: it prints each prompt to
// prompts and reads one line from input without echoing it (ttymode.Hidden),
// then ends the line the answer was typed on. Input that is no terminal — a
// pipe, a file — has no echo to turn off, and Line's buffered reader may
// already hold what follows its line, so it is answered as the end of the
// input, as Line answers it.
func SecretReader(input *os.File, prompts io.Writer) func(prompt string) (string, error) {
	return heldAs(input, ttymode.Hidden, func(prompt string) (string, error) {
		fmt.Fprint(prompts, prompt)

		secret, err := readHidden(input)

		fmt.Fprintln(prompts)

		return secret, err
	})
}

// readHidden reads one hidden line from input, as x/term's ReadPassword read
// one: Backspace, and Ctrl+H, take back the byte typed last, and Ctrl+D ends
// no answer, nothing typed yet or not. A line Ctrl+C ends answers
// cmdkit.ErrInterrupted, and what was typed before it is dropped.
func readHidden(input io.Reader) (string, error) {
	var typed []byte

	key := make([]byte, 1)

	for {
		_, err := input.Read(key)
		if errors.Is(err, io.EOF) {
			continue
		}

		if err != nil {
			return "", fmt.Errorf("reading the answer: %w", err)
		}

		switch key[0] {
		case ttymode.CtrlC:
			return "", cmdkit.ErrInterrupted
		case '\n':
			return string(typed), nil
		case '\b':
			typed = typed[:max(0, len(typed)-1)]
		case '\r':
			// Hidden reads Enter's return as a newline; one typed as itself,
			// after Ctrl+V, is passed over, as x/term passed it over.
		default:
			typed = append(typed, key[0])
		}
	}
}

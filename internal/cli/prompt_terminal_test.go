// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// SecretReader reads from a terminal, which only a pseudo-terminal can stand
// in for.

import (
	"bufio"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/ptytest"
)

// underXterm is the environment of a terminal under TERM=xterm-256color, one
// that erases a line.
func underXterm(string) string { return "xterm-256color" }

func TestSecretReaderReadsTheLineTypedAtATerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)

	_, err := typing.WriteString("s3cret-answer\n")
	if err != nil {
		t.Fatalf("typing the answer: %v", err)
	}

	var prompts strings.Builder

	// Act
	answer, err := cli.SecretReader(terminal, &prompts)("Token: ")

	// Assert
	if err != nil || answer != "s3cret-answer" {
		t.Errorf("read = %q, %v; want the line typed, without its newline", answer, err)
	}

	if prompts.String() != "Token: \n" {
		t.Errorf("printed %q, want the prompt, then a newline for the one not echoed", prompts.String())
	}
}

func TestSecretReaderSaysWhyATerminalCouldNotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	// The terminal is opened for writing alone, so reading from it fails.
	_, terminal := ptytest.Open(t)

	writeOnly, err := os.OpenFile(terminal.Name(), os.O_WRONLY|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("opening the pseudo-terminal for writing: %v", err)
	}

	t.Cleanup(func() { _ = writeOnly.Close() })

	// Act
	answer, err := cli.SecretReader(writeOnly, new(strings.Builder))("Token: ")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "reading the answer") || answer != "" {
		t.Errorf("read = %q, %v; want no answer and the read's failure", answer, err)
	}
}

func TestTerminalPromptCallsATerminalOneThatCanEraseALine(t *testing.T) {
	t.Parallel()

	// Arrange
	_, terminal := ptytest.Open(t)
	prompt := cli.TerminalPrompt(terminal, new(strings.Builder), underXterm)

	// Act
	erasable := prompt.IsTerminal(terminal)

	// Assert
	if !erasable {
		t.Error("a pseudo-terminal under TERM=xterm-256color is no terminal, want one that erases a line")
	}
}

func TestTerminalPromptAnswersAQuestionWithTheLineTypedAtTheTerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)

	_, err := typing.WriteString("y\n")
	if err != nil {
		t.Fatalf("typing the answer: %v", err)
	}

	var prompts strings.Builder

	prompt := cli.TerminalPrompt(terminal, &prompts, underXterm)

	// Act
	answer, err := prompt.Line("Remove it? [y/N]: ")

	// Assert
	if err != nil || answer != "y" || prompts.String() != "Remove it? [y/N]: " {
		t.Errorf("Line = %q, %v, printing %q; want the question asked and the line typed", answer, err, prompts.String())
	}
}

func TestTerminalPromptReadsASecretTypedAtTheTerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)

	_, err := typing.WriteString("s3cret-answer\n")
	if err != nil {
		t.Fatalf("typing the answer: %v", err)
	}

	var prompts strings.Builder

	prompt := cli.TerminalPrompt(terminal, &prompts, underXterm)

	// Act
	answer, err := prompt.Secret("Token: ")

	// Assert
	if err != nil || answer != "s3cret-answer" || prompts.String() != "Token: \n" {
		t.Errorf("Secret = %q, %v, printing %q; want the prompt and the line typed, unechoed", answer, err, prompts.String())
	}
}

func TestTerminalPromptCallsNoStreamThatCannotEraseALineATerminal(t *testing.T) {
	t.Parallel()

	_, terminal := ptytest.Open(t)
	piped := pipedInput(t, "")

	cases := map[string]struct {
		stream io.Writer
		term   string
	}{
		"a terminal under TERM=dumb": {stream: terminal, term: "dumb"},
		"a pipe":                     {stream: piped, term: "xterm"},
		"a stream that is no file":   {stream: new(strings.Builder), term: "xterm"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			prompt := cli.TerminalPrompt(terminal, new(strings.Builder), func(string) string { return tt.term })

			// Act
			erasable := prompt.IsTerminal(tt.stream)

			// Assert
			if erasable {
				t.Errorf("%s is a terminal, want none that erases a line", name)
			}
		})
	}
}

func TestTerminalOnlyReadsTheLineTypedAtATerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	typing, terminal := ptytest.Open(t)

	_, err := typing.WriteString("y\n")
	if err != nil {
		t.Fatalf("typing the answer: %v", err)
	}

	var prompts strings.Builder

	read := cli.TerminalOnly(terminal, cli.LineReader(bufio.NewReader(terminal), &prompts))

	// Act
	answer, err := read("Remove it? [y/N]: ")

	// Assert
	if err != nil || answer != "y" || prompts.String() != "Remove it? [y/N]: " {
		t.Errorf("read = %q, %v, printing %q; want the question asked and the line typed", answer, err, prompts.String())
	}
}

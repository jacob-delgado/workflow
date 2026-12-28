// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// The keys a person answers a prompt with at a terminal: Enter ends the
// answer, Backspace takes back what it follows, and Ctrl+D ends a visible
// prompt's input when nothing is typed, as they did before Ctrl+C was read
// as a key there.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/ptytest"
)

// The answers these tests type: one to see, one to hide.
const (
	typedYes    = "yes"
	typedSecret = "s3cret"
)

// shownLine is the prompt's visible read.
func shownLine(prompt cmdkit.Prompt) func(string) (string, error) { return prompt.Line }

// hiddenLine is the prompt's unechoed read.
func hiddenLine(prompt cmdkit.Prompt) func(string) (string, error) { return prompt.Secret }

func TestAPromptReadsTheKeysAPersonAnswersWith(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		read    func(cmdkit.Prompt) func(string) (string, error)
		keys    string
		answer  string
		wantErr error
	}{
		"a visible answer ends at Enter":               {read: shownLine, keys: typedYes + "\r", answer: typedYes},
		"a visible answer takes Backspace":             {read: shownLine, keys: "yex\x7fs\r", answer: typedYes},
		"Ctrl+D on an empty visible answer ends input": {read: shownLine, keys: "\x04", wantErr: io.EOF},
		"a hidden answer ends at Enter":                {read: hiddenLine, keys: typedSecret + "\r", answer: typedSecret},
		"a hidden answer takes Backspace":              {read: hiddenLine, keys: "s3crex\x7ft\r", answer: typedSecret},
		"a hidden answer takes Ctrl+H":                 {read: hiddenLine, keys: "s3crex\bt\r", answer: typedSecret},
		"Ctrl+D on an empty hidden answer is passed": {
			read: hiddenLine, keys: "\x04" + typedSecret + "\r", answer: typedSecret,
		},
		// Ctrl+V types the carriage return as it is, rather than as Enter.
		"a hidden answer passes over a typed return": {read: hiddenLine, keys: "s3c\x16\rret\r", answer: typedSecret},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			typing, terminal := ptytest.Open(t)

			_, err := typing.WriteString(tt.keys)
			if err != nil {
				t.Fatalf("typing %q: %v", tt.keys, err)
			}

			read := tt.read(cli.TerminalPrompt(terminal, new(strings.Builder), underXterm))

			// Act
			answer, err := read("? ")

			// Assert
			if answer != tt.answer || !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Errorf("read %q = %q, %v; want %q, %v", tt.keys, answer, err, tt.answer, tt.wantErr)
			}
		})
	}
}

// typingOnceAsked is where a prompt is printed at a terminal: once the
// prompt shows, it types keys there, as a person answers what is asked, and
// it keeps what was printed.
type typingOnceAsked struct {
	typing *os.File
	keys   string
	shown  strings.Builder
}

// Write keeps what is printed, and types the keys once the prompt shows.
func (a *typingOnceAsked) Write(printed []byte) (int, error) {
	if a.shown.Len() == 0 {
		_, err := a.typing.WriteString(a.keys)
		if err != nil {
			return 0, fmt.Errorf("typing the answer: %w", err)
		}
	}

	written, _ := a.shown.Write(printed)

	return written, nil
}

func TestCtrlCAtAPromptAnswersInterruptedWithNothingTyped(t *testing.T) {
	t.Parallel()

	cases := map[string]func(cmdkit.Prompt) func(string) (string, error){
		"a visible answer": shownLine,
		"a hidden answer":  hiddenLine,
	}

	for name, read := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			typing, terminal := ptytest.Open(t)
			asked := &typingOnceAsked{typing: typing, keys: "half-an-answer\x03"}
			prompt := cli.TerminalPrompt(terminal, asked, underXterm)

			// Act
			answer, err := read(prompt)("? ")

			// Assert
			if answer != "" || !errors.Is(err, cmdkit.ErrInterrupted) {
				t.Errorf("read = %q, %v; want no answer and cmdkit.ErrInterrupted", answer, err)
			}

			if asked.shown.String() != "? \n" {
				t.Errorf("printed %q, want the prompt, then the line it was answered on ended", asked.shown.String())
			}
		})
	}
}

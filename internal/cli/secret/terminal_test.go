// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

// A credential is kept and removed by the person at a terminal: no program
// pipes one in, answers for one, or passes --yes past the question.

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
)

// atATerminal is what a credential's command says to do without one.
const atATerminal = "run it at a terminal"

func TestSecretSetWithTheValuePipedInKeepsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))
	pipedIn := cmdkit.Prompt{
		Line: clitest.AnswersThenEnds(), Secret: clitest.AnswersThenEnds(), Input: strings.NewReader(jiraToken + "\n"),
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, pipedIn, "secret", "set", "jira")

	// Assert
	wantExit(t, err, 2)

	if !errors.Is(err, cmdkit.ErrNoTerminal) || !strings.Contains(printed.Stderr, atATerminal) {
		t.Errorf("secret set jira, piped = %v, saying %q; want no terminal to type it at, and to run it at one",
			err, printed.Stderr)
	}

	if kept.storedJira() {
		t.Error("the keychain was handed the token piped in")
	}
}

func TestSecretRemoveWithNoTerminalToAnswerItsQuestionRemovesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep(jiraItem, jiraToken)
	where := homeWithJira(t, onLinux(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.Scripted(nil, nil), "secret", "remove", "jira")

	// Assert
	wantExit(t, err, 2)

	if !errors.Is(err, cmdkit.ErrNoTerminal) || !strings.Contains(printed.Stderr, atATerminal) {
		t.Errorf("secret remove jira, no terminal = %v, saying %q; want no terminal to answer on, and to run it at one",
			err, printed.Stderr)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("the Secret Service keeps %q under %q, want the token left there", got, jiraItem)
	}
}

func TestSecretRemoveAsksFirstAndADeclineRemovesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	kept.keep(jiraItem, jiraToken)
	where := homeWithJira(t, onMacOS(kept))

	var asked []string

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.Answering("n", &asked), "secret", "remove", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret remove jira, declined = %v", err)
	}

	if len(asked) != 1 || !strings.Contains(asked[0], "Remove the Jira token for "+jiraAt) {
		t.Errorf("asked %q, want one question naming the token and its address", asked)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("a declined remove left %q under %q, want the token kept", got, jiraItem)
	}

	if !strings.Contains(printed.Stderr, "Nothing removed.") {
		t.Errorf("stderr = %q, want a note that nothing was removed", printed.Stderr)
	}
}

func TestNoSecretCommandTakesYes(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"secret set jira --yes", "secret remove jira --yes"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := newKeyring()
			kept.keep(jiraItem, jiraToken)
			where := homeWithJira(t, onLinux(kept))

			// Act
			_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), strings.Fields(command)...)

			// Assert
			wantExit(t, err, 2)

			if err == nil || !strings.Contains(err.Error(), "--yes") || kept.keptJira() != jiraToken {
				t.Errorf("%s = %v, want --yes refused as a flag it does not take, the token left", command, err)
			}
		})
	}
}

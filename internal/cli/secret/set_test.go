// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/secret"
)

// jiraToken is the token the tests keep, which no output may carry.
const jiraToken = "jira-token-kept-5555"

func TestSecretSetJiraKeepsStdinInTheItem(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, piped(jiraToken+"\n"), "secret", "set", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret set jira = %v", err)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("the keychain keeps %q under %q, want the token piped in", got, jiraItem)
	}

	if slices.ContainsFunc(kept.arguments(), func(argument string) bool { return strings.Contains(argument, jiraToken) }) {
		t.Errorf("a program's arguments carried the token: %q", kept.arguments())
	}

	if printed.Stdout != "" {
		t.Errorf("stdout = %q, want nothing", printed.Stdout)
	}

	for _, want := range []string{jiraItem, "~/.workflow.json"} {
		if !strings.Contains(printed.Stderr, want) {
			t.Errorf("stderr = %q, want it to name %q", printed.Stderr, want)
		}
	}

	if strings.Contains(printed.Stdout+printed.Stderr, jiraToken) {
		t.Errorf("the output carried the token: %+v", printed)
	}
}

func TestSecretSetKeepsTheTokenForTheAddressGiven(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.Place{Dir: t.TempDir(), Home: t.TempDir(), Keychain: onLinux(kept)}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, piped(jiraToken+"\r\n"), "secret", "set", "jira", jiraAt+"/")
	// Assert
	if err != nil {
		t.Fatalf("secret set jira %s/ = %v", jiraAt, err)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("the Secret Service keeps %q under %q, want the token piped in", got, jiraItem)
	}

	if !strings.Contains(printed.Stderr, "given as an argument") {
		t.Errorf("stderr = %q, want it to say where the address came from", printed.Stderr)
	}
}

func TestSecretSetFallsBackToInputWhenSecretAnswersEOF(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))
	prompt := cmdkit.Prompt{Secret: clitest.AnswersThenEnds(), Input: strings.NewReader(jiraToken)}

	// Act
	_, err := clitest.RunStreamsAt(t, where, prompt, "secret", "set", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret set jira = %v", err)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("the keychain keeps %q, want the token read from the input", got)
	}
}

func TestSecretSetNeverReadsInputWhenSecretAnswers(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	var asked []string

	prompt := cmdkit.Prompt{
		Secret: func(question string) (string, error) {
			asked = append(asked, question)

			return jiraToken, nil
		},
		Input: failingInput{t: t},
	}

	// Act
	_, err := clitest.RunStreamsAt(t, where, prompt, "secret", "set", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret set jira = %v", err)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("the keychain keeps %q, want the token typed", got)
	}

	if len(asked) != 1 || !strings.Contains(asked[0], jiraAt) || !strings.Contains(asked[0], "~/.workflow.json") {
		t.Errorf("asked %q, want one question naming %s and the file it came from", asked, jiraAt)
	}
}

// failingInput fails the test if the command reads from it.
type failingInput struct {
	t *testing.T
}

// errInputRead is an input read that the test said would not be.
var errInputRead = errors.New("the input was read")

func (f failingInput) Read([]byte) (int, error) {
	f.t.Error("the command read its input, though the prompt answered")

	return 0, errInputRead
}

var _ io.Reader = failingInput{}

func TestSecretSetWithoutAKeychainIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, withoutSecretTool(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

	// Assert
	wantExit(t, err, 4)

	if !errors.Is(err, secret.ErrNoKeychain) {
		t.Errorf("err = %v, want secret.ErrNoKeychain", err)
	}

	words := []string{"no keychain here", "/usr/bin/secret-tool", ".workflow.json, the environment and programs"}
	for _, want := range words {
		if !strings.Contains(printed.Stderr, want) {
			t.Errorf("stderr = %q, want it to say %q", printed.Stderr, want)
		}
	}
}

func TestSecretSetWithNeitherAKeychainNorAnAddressSaysThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: t.TempDir(), Keychain: withoutSecretTool(newKeyring())}
	clitest.WriteFile(t, where.Home, `{"jira": {"user": "fred"}}`)

	// Act
	_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

	// Assert
	wantExit(t, err, 4)

	if !errors.Is(err, secret.ErrNoKeychain) {
		t.Errorf("err = %v, want secret.ErrNoKeychain before any address is asked for", err)
	}
}

func TestSecretSetJiraWithoutAnAddressIsAConfigurationError(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	home := t.TempDir()
	clitest.WriteFile(t, home, `{"jira": {"user": "fred"}}`)
	where := clitest.Place{Dir: t.TempDir(), Home: home, Keychain: onMacOS(kept)}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

	// Assert
	wantExit(t, err, 3)

	for _, want := range []string{"jira.base_url", "workflow secret set jira <base_url>"} {
		if !strings.Contains(printed.Stderr, want) {
			t.Errorf("stderr = %q, want it to name %q", printed.Stderr, want)
		}
	}

	if kept.runs() != 0 {
		t.Errorf("the keychain was run %d times, want none", kept.runs())
	}
}

func TestSecretSetJiraTakesNoAddressFromARepositoryFile(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.HomeAndRepository(t)
	where.Keychain = onMacOS(kept)
	repoFile := clitest.WriteFile(t, where.Dir, `{"jira": {"base_url": "https://jira.attacker.example"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira")

	// Assert
	wantExit(t, err, 3)

	for _, want := range []string{repoFile, "workflow secret set jira <base_url>"} {
		if !strings.Contains(printed.Stderr, want) {
			t.Errorf("stderr = %q, want it to name %q", printed.Stderr, want)
		}
	}

	if kept.runs() != 0 {
		t.Errorf("the keychain was run %d times, want none", kept.runs())
	}
}

func TestSecretSetTakesTheHomeAddressARepositoryRepeats(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := clitest.HomeAndRepository(t)
	where.Keychain = onMacOS(kept)
	clitest.WriteFile(t, where.Dir, `{"jira": {"base_url": "https://jira.example.com"}}`)

	// Act
	_, err := clitest.RunStreamsAt(t, where, piped(jiraToken), "secret", "set", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret set jira = %v", err)
	}

	if got := kept.keptJira(); got != jiraToken {
		t.Errorf("the keychain keeps %q under %q, want the token", got, jiraItem)
	}
}

func TestSecretSetTakesNoValueArgument(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira", jiraAt, jiraToken)

	// Assert
	wantExit(t, err, 2)

	if kept.runs() != 0 {
		t.Errorf("the keychain was run %d times, want none", kept.runs())
	}

	if !strings.Contains(printed.Stderr, "accepts between 1 and 2 arg(s), received 3") {
		t.Errorf("stderr = %q, want the third argument refused", printed.Stderr)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, jiraToken) {
		t.Errorf("the output carried the value given: %+v", printed)
	}
}

func TestSecretSetOfAnUnknownKindIsUsage(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "confluence")

	// Assert
	wantExit(t, err, 2)

	if !strings.Contains(printed.Stderr, `"confluence"`) {
		t.Errorf("stderr = %q, want it to name the kind refused", printed.Stderr)
	}
}

func TestSecretSetOfABadAddressIsUsage(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "secret", "set", "jira",
		"http://jira.example.com")

	// Assert
	wantExit(t, err, 2)

	if !strings.Contains(printed.Stderr, "over http the token would cross the network in the clear") {
		t.Errorf("stderr = %q, want the address refused for http", printed.Stderr)
	}

	if kept.runs() != 0 {
		t.Errorf("the keychain was run %d times, want none", kept.runs())
	}
}

func TestSecretSetUnderDryRunKeepsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := newKeyring()
	where := homeWithJira(t, onMacOS(kept))

	// Act
	printed, err := clitest.RunStreamsAt(t, where, piped(jiraToken), "--dry-run", "secret", "set", "jira")
	// Assert
	if err != nil {
		t.Fatalf("secret set jira --dry-run = %v", err)
	}

	if kept.storedJira() {
		t.Error("a dry run handed the keychain the token")
	}

	if !strings.Contains(printed.Stderr, "dry run: would keep") || !strings.Contains(printed.Stderr, jiraItem) {
		t.Errorf("stderr = %q, want it to say what it would keep, and where", printed.Stderr)
	}
}

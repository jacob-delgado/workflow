// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// What the root's help says of setting workflow up, and the guide `workflow
// help agents` gives a program that drives it.

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
)

func TestRootHelpKeepsTheSlackWebhookInTheKeychain(t *testing.T) {
	t.Parallel()

	// Act
	output, err := clitest.Run(t, t.TempDir(), "--help")
	// Assert
	if err != nil {
		t.Fatalf("--help: %v", err)
	}

	_, steps, _ := strings.Cut(output, "Slack incoming webhook")
	steps, _, _ = strings.Cut(steps, "Slack user token")

	if !strings.Contains(steps, `"workflow secret set webhook`) || !strings.Contains(steps, "messaging.webhook ") {
		t.Errorf("the Slack webhook's steps do not keep it in the keychain by name:\n%s", steps)
	}
}

func TestHelpAgentsPrintsTheGuideForAnAgent(t *testing.T) {
	t.Parallel()

	// Act
	printed, err := clitest.RunStreams(t, t.TempDir(), clitest.UnusedPrompt(t), "help", "agents")
	// Assert
	if err != nil {
		t.Fatalf("help agents: %v (%+v)", err, printed)
	}

	wants := []string{"--dry-run (-n)", "--yes (-y)", "EXIT STATUS", "untrusted", "in the background", "a terminal"}
	for _, want := range wants {
		if !strings.Contains(printed.Stdout, want) {
			t.Errorf("help agents does not say %q on stdout:\n%s", want, printed.Stdout)
		}
	}
}

func TestRootHelpPointsAnAgentAtItsGuideFirst(t *testing.T) {
	t.Parallel()

	// Act
	output, err := clitest.Run(t, t.TempDir(), "--help")
	// Assert
	if err != nil {
		t.Fatalf("--help: %v", err)
	}

	pointer := strings.Index(output, "workflow help agents")
	if pointer < 0 || pointer > strings.Index(output, "CONFIGURATION") {
		t.Errorf("the root help does not point an agent at workflow help agents before its sections:\n%s", output)
	}
}

func TestTheAgentsGuideNamesEveryCommandThatPrintsJSON(t *testing.T) {
	t.Parallel()

	// Arrange
	printing := commandsPrintingJSON(cli.NewRootCmd(cmdkit.Prompt{}))

	// Act
	guide, err := clitest.Run(t, t.TempDir(), "help", "agents")

	// Assert
	if err != nil || len(printing) == 0 {
		t.Fatalf("help agents = %v, over %d commands printing JSON", err, len(printing))
	}

	for _, path := range printing {
		if !namedWithJSON(guide, path) {
			t.Errorf("help agents names no line running `%s` with --json:\n%s", path, guide)
		}
	}
}

// commandsPrintingJSON is the path of every command under root that takes
// --json.
func commandsPrintingJSON(root *cobra.Command) []string {
	var paths []string

	for _, cmd := range everyCommand(root) {
		if cmd.Flags().Lookup("json") != nil {
			paths = append(paths, cmd.CommandPath())
		}
	}

	return paths
}

// namedWithJSON reports whether a line of guide runs path, and nothing
// longer, with --json.
func namedWithJSON(guide, path string) bool {
	for line := range strings.Lines(guide) {
		_, after, found := strings.Cut(line, path+" ")
		if found && strings.Contains(after, "--json") {
			return true
		}
	}

	return false
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
)

// agentsPage is the page that sets a coding agent up to drive workflow, with
// the permissions a Claude Code project grants it.
const agentsPage = "../../docs/content/docs/agents.md"

// permissions is the permissions block of a Claude Code settings file.
type permissions struct {
	Permissions struct {
		Allow []string `json:"allow"`
		Ask   []string `json:"ask"`
		Deny  []string `json:"deny"`
	} `json:"permissions"`
}

func TestDocsTheAgentsPageAsksBeforeEveryWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	writes := commandsTakingYes(cli.NewRootCmd(cmdkit.Prompt{}))

	// Act
	rules := agentsPermissions(t)

	// Assert
	if len(writes) == 0 {
		t.Fatal("no command takes --yes, so the test would check nothing")
	}

	for _, path := range writes {
		rule := "Bash(" + path + " *)"
		if !slices.Contains(rules.Permissions.Ask, rule) || slices.Contains(rules.Permissions.Allow, rule) {
			t.Errorf("%s does not ask before `%s`: want %q among its ask rules alone", agentsPage, path, rule)
		}
	}

	// Each credential command, and --web, is denied with a flag before its
	// name too, which the rule that names it first would leave to the ask
	// rule for a flag.
	for _, rule := range []string{
		"Bash(workflow secret *)", "Bash(workflow * secret *)", "Bash(workflow slack *)", "Bash(workflow * slack *)",
		"Bash(workflow *config*init*)", "Bash(workflow *--web*)",
		"Bash(security *)", "Bash(secret-tool *)", "Bash(script *)", "Bash(expect *)",
	} {
		if !slices.Contains(rules.Permissions.Deny, rule) {
			t.Errorf("%s does not deny %q", agentsPage, rule)
		}
	}
}

// commandsTakingYes is the path of every command under root that takes
// --yes: every write a script may run unattended.
func commandsTakingYes(root *cobra.Command) []string {
	var paths []string

	for _, cmd := range everyCommand(root) {
		if cmd.Flags().Lookup("yes") != nil {
			paths = append(paths, cmd.CommandPath())
		}
	}

	return paths
}

// agentsPermissions is the permissions block in the agents page's first JSON
// code block.
func agentsPermissions(t *testing.T) permissions {
	t.Helper()

	contents, err := os.ReadFile(agentsPage)
	if err != nil {
		t.Fatalf("read %s: %v", agentsPage, err)
	}

	_, block, found := strings.Cut(string(contents), "```json\n")
	block, _, closed := strings.Cut(block, "```")

	var rules permissions

	if !found || !closed {
		t.Fatalf("%s has no JSON code block", agentsPage)
	}

	err = json.Unmarshal([]byte(block), &rules)
	if err != nil {
		t.Fatalf("%s's JSON code block does not parse: %v", agentsPage, err)
	}

	return rules
}

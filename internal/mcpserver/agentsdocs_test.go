// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// agentsPage is the page that sets a coding agent up, with the permissions
// a Claude Code project grants it.
const agentsPage = "../../docs/content/docs/agents.md"

// agentsRules are the rules of the agents page's first JSON code block.
type agentsRules struct {
	Permissions struct {
		Allow []string `json:"allow"`
		Ask   []string `json:"ask"`
	} `json:"permissions"`
}

// agentsPermissions are the rules the agents page sets.
func agentsPermissions(t *testing.T) agentsRules {
	t.Helper()

	contents, err := os.ReadFile(agentsPage)
	if err != nil {
		t.Fatalf("read %s: %v", agentsPage, err)
	}

	_, block, found := strings.Cut(string(contents), "```json\n")
	block, _, closed := strings.Cut(block, "```")

	var rules agentsRules

	if !found || !closed {
		t.Fatalf("%s has no JSON code block", agentsPage)
	}

	err = json.Unmarshal([]byte(block), &rules)
	if err != nil {
		t.Fatalf("%s's JSON code block does not parse: %v", agentsPage, err)
	}

	return rules
}

func TestDocsTheAgentsPageAsksBeforeEveryToolThatWrites(t *testing.T) {
	t.Parallel()

	// Arrange
	offered := toolNames(t, serve(t, answeringDeps("")))

	// Act
	rules := agentsPermissions(t)
	allow, ask := rules.Permissions.Allow, rules.Permissions.Ask

	// Assert
	for name, hints := range offered {
		rule := "mcp__workflow__" + name
		if hints.ReadOnlyHint && !slices.Contains(allow, rule) {
			t.Errorf("%s does not allow the read %s: want %q among its allow rules", agentsPage, name, rule)
		}

		if !hints.ReadOnlyHint && (!slices.Contains(ask, rule) || slices.Contains(allow, rule)) {
			t.Errorf("%s does not ask before the write %s: want %q among its ask rules alone", agentsPage, name, rule)
		}
	}

	for _, whole := range []string{"mcp__workflow", "mcp__workflow__*"} {
		if slices.Contains(allow, whole) {
			t.Errorf("%s allows %q, every write among it", agentsPage, whole)
		}
	}
}

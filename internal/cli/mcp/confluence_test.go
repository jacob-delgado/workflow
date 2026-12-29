// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

func TestMCPOffersTheConfluenceToolsWhereConfluenceIsSet(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence("https://wiki.example.com"))

	// Act
	printed, err := converseIn(t, repo, []string{initialize, initialized, listTools})

	// Assert
	wantExit(t, err, 0)

	var listed struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}

	_ = json.Unmarshal(answerTo(messages(t, printed.Stdout), 2), &listed)

	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}

	if joined := strings.Join(names, ","); !strings.Contains(joined, "confluence_search") ||
		!strings.Contains(joined, "page_read") {
		t.Errorf("tools/list offered %s, want confluence_search and page_read", joined)
	}
}

func TestMCPHelpNamesConfluenceAndWhatItWidens(t *testing.T) {
	t.Parallel()

	// Act
	output, err := clitest.Run(t, t.TempDir(), "mcp", "--help")

	// Assert
	wantExit(t, err, 0)

	help := strings.Join(strings.Fields(output), " ")
	if !strings.Contains(help, "Confluence") || !strings.Contains(help, "a page only you may read") {
		t.Errorf("mcp --help = %q, want it to name Confluence and what reading it widens", help)
	}
}

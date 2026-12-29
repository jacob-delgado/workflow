// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcp_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/store"
)

func TestAnMCPWriteIsAuditedInTheStoreOfItsRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.GithubRepo(t, "feat/PROJ-7-redact")
	clitest.WriteFile(t, clitest.Home(t), `{"jira":{"project":"`+configuredProject+`"}}`)
	home := clitest.Home(t)

	// Act
	_, err := converseAt(t, clitest.Place{Dir: repo, Home: home},
		[]string{initialize, initialized, commentOn("OTHER-9")}, "--tier", "notify")

	// Assert
	wantExit(t, err, 0)

	written := clitest.Audited(t, home)
	if len(written) != 1 || written[0].Surface != "mcp" || written[0].Write != "addComment" ||
		written[0].Subject != "OTHER-9" || written[0].Outcome != store.AuditRefused {
		t.Errorf("the audit holds %+v; want the comment on OTHER-9 recorded as refused over MCP", written)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

func TestBranchRefusesATemplateHoldingATerminalControlWithoutPrintingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	server := clitest.JiraServer(t, http.StatusOK, clitest.IssueFixture("PROJ-7", "Bug", "login"), new(atomic.Bool))
	repo := repoForBranch(t, server.URL)
	clitest.WriteFile(t, clitest.Home(t), `{"jira": {"base_url": "`+server.URL+`", "token": "jira-token-for-tests"}, `+
		`"branch": {"template": "\u001b]0;title\u0007{key}"}, `+clitest.SlackWebhook+`}`)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "branch", "PROJ-7", "--dry-run")

	// Assert
	wantExit(t, err, 3)

	if !strings.Contains(printed.Stderr, "branch.template") ||
		strings.ContainsAny(printed.Stdout+printed.Stderr, "\x1b\x07") {
		t.Errorf("branch printed a terminal control from its template, or named no setting:\nstdout:\n%q\nstderr:\n%q",
			printed.Stdout, printed.Stderr)
	}
}

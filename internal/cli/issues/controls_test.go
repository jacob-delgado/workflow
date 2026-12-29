// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package issues_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

func TestAViewNameHoldingATerminalControlIsRefusedWithoutPrintingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	baseURL, _ := trackerJira(t, trackerAnswers{search: clitest.SearchFixture("PROJ-7")})
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t),
		trackerConfig(baseURL, `,"views":[{"name":"\u001b]0;title\u0007Mine","jql":"x"}]`))

	// Act
	_, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "issues", "--view", "nope")

	// Assert
	wantExit(t, err, 3)

	if err == nil || !strings.Contains(err.Error(), "jira.views[0].name") || strings.ContainsAny(err.Error(), "\x1b\x07") {
		t.Errorf("issues --view nope = %q; want the view's name refused, with no terminal control", err)
	}
}

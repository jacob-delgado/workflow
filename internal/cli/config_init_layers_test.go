// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
)

func TestConfigShowNamesEveryFileInEffect(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)
	clitest.WriteFile(t, where.Dir, `{"jira": {"project": "OSS"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	home, repo := filepath.Join(where.Home, config.FileName), filepath.Join(where.Dir, config.FileName)
	if err != nil || !strings.Contains(printed.Stderr, home) || !strings.Contains(printed.Stderr, repo) {
		t.Errorf("config show = %v, said:\n%s\nwant it to name %s and %s", err, printed.Stderr, repo, home)
	}
}

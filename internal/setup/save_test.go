// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// outsideContents is what a file a configuration file links to holds before
// a save.
const outsideContents = "export PATH=$HOME/bin:$PATH\n"

// linkedTo makes the home file in where a link to a file outside it holding
// outsideContents, and returns that file.
func linkedTo(t *testing.T, where setup.Where) string {
	t.Helper()

	target := filepath.Join(t.TempDir(), "profile")

	err := os.WriteFile(target, []byte(outsideContents), 0o600)
	if err != nil {
		t.Fatalf("writing the file the link names: %v", err)
	}

	err = os.Symlink(target, where.Path())
	if err != nil {
		t.Fatalf("linking the file: %v", err)
	}

	return target
}

func TestSaveFollowsAHomeFileThatIsALink(t *testing.T) {
	t.Parallel()

	// Arrange
	where := setup.Where{HomeDir: t.TempDir()}
	target := linkedTo(t, where)
	cfg := config.Default()
	cfg.Jira.BaseURL = jiraAddress

	// Act
	_, err := where.Save(cfg)

	// Assert
	saved, _, loadErr := config.LoadLayersAt(config.Files{Home: target})
	if err != nil || loadErr != nil || saved.Jira.BaseURL != jiraAddress {
		t.Errorf("Save through a linked home file = %v; the file it names loads %+v (%v); want it written there",
			err, saved.Jira, loadErr)
	}
}

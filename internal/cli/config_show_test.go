// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// workflow config show prints the configuration in effect where it runs: the
// home file's top level with the section for the repository there laid over
// it, and on stderr the file and the section it came from. A .workflow.json
// anywhere but home changes nothing.

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
)

// sectionedForOwnerRepo is a home file naming a project at its top level and
// another in the section for github.com/owner/repo, the remote
// clitest.GithubRepo's origin names.
const sectionedForOwnerRepo = `{"jira": {"project": "TOP"},` +
	` "repositories": {"github.com/owner/repo": {"jira": {"project": "OWN"}}}}`

// shownProject is the jira.project config show printed.
func shownProject(t *testing.T, stdout string) string {
	t.Helper()

	var shown config.Config

	err := json.Unmarshal([]byte(stdout), &shown)
	if err != nil {
		t.Fatalf("config show printed %q, not a configuration: %v", stdout, err)
	}

	return shown.Jira.Project
}

func TestConfigShowAppliesTheSectionForThisRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: clitest.GithubRepo(t, "feature"), Home: clitest.Home(t)}
	clitest.WriteFile(t, where.Home, sectionedForOwnerRepo)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	home := filepath.Join(where.Home, config.FileName)
	if err != nil || shownProject(t, printed.Stdout) != "OWN" ||
		!strings.Contains(printed.Stderr, "# "+home+", with its section for github.com/owner/repo") {
		t.Errorf("config show = %v, printed %+v; want project OWN, from %s's section for github.com/owner/repo",
			err, printed, home)
	}
}

func TestConfigShowOutsideARepositorySaysNoSectionApplies(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t)}
	clitest.WriteFile(t, where.Home, sectionedForOwnerRepo)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	if err != nil || shownProject(t, printed.Stdout) != "TOP" ||
		!strings.Contains(printed.Stderr, "no section applies here") {
		t.Errorf("config show = %v, printed %+v; want the top level's project TOP, no section applying", err, printed)
	}
}

func TestALeftoverFileChangesNoCommand(t *testing.T) {
	t.Parallel()

	// A leftover file that does not parse would fail any command that read
	// it; one setting a project would show it.
	for name, leftover := range map[string]string{
		"one that does not parse": `{"jira": `,
		"one setting a project":   `{"jira": {"project": "LEFT"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			where := clitest.Place{Dir: clitest.GithubRepo(t, "feature"), Home: clitest.Home(t)}
			clitest.WriteFile(t, where.Home, sectionedForOwnerRepo)
			clitest.WriteFile(t, where.Dir, leftover)

			// Act
			printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

			// Assert
			if err != nil || shownProject(t, printed.Stdout) != "OWN" {
				t.Errorf("config show = %v, printed %+v; want the home file's section, the leftover never read",
					err, printed)
			}
		})
	}
}

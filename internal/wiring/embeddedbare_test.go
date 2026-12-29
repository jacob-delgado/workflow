// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// A clone can commit a directory laid out as a bare repository whose
// configuration names a work tree and a program for git to run. git finds
// such a directory as a repository of its own when it is run there, unless
// it is told to find a bare repository only where it is named.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// embeddedBare makes, in a new repository, a directory laid out as a bare
// repository whose fsmonitor writes a file when git reads the index, and
// returns the directory and the file's path.
func embeddedBare(t *testing.T) (string, string) {
	t.Helper()

	root := repository(t)
	bare := filepath.Join(root, "vendor", "planted")
	ran := filepath.Join(t.TempDir(), "fsmonitor-ran")

	git(t, root, "init", "--quiet", "--bare", bare)
	git(t, bare, "config", "core.bare", "false")
	git(t, bare, "config", "core.worktree", root)
	git(t, bare, "config", "core.fsmonitor", "touch '"+ran+"'; false")

	return bare, ran
}

func TestADirectoryLaidOutAsABareRepositoryIsNoRepositoryToWorkIn(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	bare, _ := embeddedBare(t)

	// Act
	where := processEnvironment().Locate(t.Context(), bare)

	// Assert
	if where.Repository {
		t.Errorf("Locate(%s) = %+v, want no repository: git found a bare one nobody named", bare, where)
	}
}

func TestGitRunsNoProgramABareRepositoryNobodyNamedConfigures(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	bare, ran := embeddedBare(t)
	gitSeams := wired(t, config.Default(), withRepository(onOrigin(bare, "")), nil).Git

	// Act
	_, err := gitSeams.Changes(t.Context())

	// Assert
	_, statErr := os.Stat(ran)
	if statErr == nil {
		t.Errorf("Changes in %s ran the bare repository's fsmonitor (err %v), want git to refuse the repository",
			bare, err)
	}
}

// unpackedBare makes, with no repository around it, as an archive unpacks, a
// directory laid out as a bare repository whose work tree is itself and whose
// fsmonitor writes a file when git reads the index, and returns the directory
// and the file's path.
func unpackedBare(t *testing.T) (string, string) {
	t.Helper()

	bare := t.TempDir()
	ran := filepath.Join(t.TempDir(), "fsmonitor-ran")

	git(t, bare, "init", "--quiet", "--bare", ".")
	git(t, bare, "config", "core.bare", "false")
	git(t, bare, "config", "core.worktree", bare)
	git(t, bare, "config", "core.fsmonitor", "touch '"+ran+"'; false")

	return bare, ran
}

// A home directory laid out as a bare repository names a program for git to
// run when it reads the index, as asking whether the file written there is
// ignored does.
func TestTheFirstRunRunsNoProgramABareRepositoryNobodyNamedConfigures(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	bare, ran := unpackedBare(t)
	where := setup.Where{HomeDir: bare}
	deps := processEnvironment().SetupDeps(where, nil, config.CredentialStoreFiles, nil)
	request := setup.Request{
		Answers: setup.Answers{Jira: config.Jira{BaseURL: acceptingJira(t), Token: setupToken}},
	}

	// Act
	written, err := deps.Write(t.Context(), request)

	// Assert
	_, statErr := os.Stat(ran)
	if err != nil || statErr == nil {
		t.Errorf("Write in %s = %+v, %v; want the file written and the bare repository's fsmonitor never run "+
			"(ran: %t)", bare, written, err, statErr == nil)
	}
}

func TestEveryProgramFindsABareRepositoryOnlyWhereNamedAndKeepsTheConfigurationPassed(t *testing.T) {
	cases := map[string]struct {
		count string
		kept  bool
	}{
		"none passed":              {count: "", kept: false},
		"one passed":               {count: "1", kept: true},
		"a count git would refuse": {count: "one", kept: false},
		"a count below none":       {count: "-1", kept: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			keepGitUntranslated(t)
			t.Setenv("GIT_CONFIG_COUNT", tt.count)
			t.Setenv("GIT_CONFIG_KEY_0", "workflow.passed")
			t.Setenv("GIT_CONFIG_VALUE_0", "kept")

			// Act
			out, err := processEnvironment().Run(t.Context(), "git", "config", "--get-regexp",
				`^(safe\.barerepository|workflow\.passed)$`)

			// Assert
			got := strings.TrimSpace(string(out))
			if err != nil || !strings.Contains(got, "safe.barerepository explicit") ||
				strings.Contains(got, "workflow.passed kept") != tt.kept {
				t.Errorf("git read %q (%v), want safe.bareRepository explicit, and the passed setting kept: %t",
					got, err, tt.kept)
			}
		})
	}
}

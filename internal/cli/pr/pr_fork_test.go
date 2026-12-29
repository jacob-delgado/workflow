// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package pr_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// forkRepo is a fork's clone on a branch with a commit of its own: origin is
// the contributor's fork, whose pushes land in a bare repository on disk, and
// upstream the repository it was forked from, fetched. It returns the clone and
// the bare repository.
func forkRepo(t *testing.T, branch string) (string, string) {
	t.Helper()

	repo := clitest.PRRepo(t, branch)
	bare := t.TempDir()
	clitest.Git(t, bare, "init", "--bare", "--quiet")
	clitest.Git(t, repo, "remote", "add", "origin", "https://github.com/contributor/repo.git")
	clitest.Git(t, repo, "config", "remote.origin.pushurl", bare)
	clitest.Git(t, repo, "remote", "add", "upstream", "https://github.com/owner/repo.git")
	clitest.Git(t, repo, "update-ref", "refs/remotes/upstream/main", "main")

	return repo, bare
}

// In a fork's clone the pull request opens on upstream, from the branch on
// the fork origin names: GitHub's owner:branch head.
func TestPROpensOnTheBaseFromAForksPushRemote(t *testing.T) {
	t.Parallel()

	// Arrange
	sent := filepath.Join(t.TempDir(), "sent")
	clitest.FakeGh(t, clitest.GhResponses{SentLog: sent})
	repo, bare := forkRepo(t, "fix/PROJ-2-thing")
	clitest.WriteFile(t, clitest.Home(t), `{"forge":{"cli":true,"kind":"github","host":"github.com"}}`)

	// Act
	output, err := clitest.Run(t, repo, "pr", "--yes")
	// Assert
	if err != nil {
		t.Fatalf("pr --yes: %v (%s)", err, output)
	}

	if !strings.Contains(clitest.GitOutput(t, bare, "branch", "--list", "fix/PROJ-2-thing"), "fix/PROJ-2-thing") {
		t.Error("the branch was not pushed to the fork before opening")
	}

	log, _ := os.ReadFile(sent)
	if !strings.Contains(string(log), "repos/owner/repo/pulls") ||
		!strings.Contains(string(log), `"head":"contributor:fix/PROJ-2-thing"`) ||
		!strings.Contains(string(log), `"base":"main"`) {
		t.Errorf("gh was sent %s, want the pull request opened on owner/repo from contributor's branch into main", log)
	}
}

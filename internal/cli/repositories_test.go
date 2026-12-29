// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// repositoriesReport is what `workflow repositories --json` prints, as far as
// these tests read it.
type repositoriesReport struct {
	Here struct {
		Dir  string `json:"dir"`
		Root string `json:"root"`
	} `json:"here"`
	Worktrees []struct {
		Dir    string `json:"dir"`
		Branch string `json:"branch"`
		State  string `json:"state"`
	} `json:"worktrees"`
	WorktreesError string            `json:"worktrees_error"`
	Favorites      []json.RawMessage `json:"favorites"`
	FavoritesKept  bool              `json:"favorites_kept"`
}

// decodeRepositories parses stdout as `repositories --json`'s report, failing
// the test when it is anything else.
func decodeRepositories(t *testing.T, stdout string) repositoriesReport {
	t.Helper()

	var report repositoriesReport

	err := json.Unmarshal([]byte(stdout), &report)
	if err != nil {
		t.Fatalf("repositories --json printed something other than JSON: %v\n%s", err, stdout)
	}

	return report
}

// repoWithWorktree is a repository, its root as git names it, and a second
// worktree beside it on the branch "other".
func repoWithWorktree(t *testing.T) (string, string) {
	t.Helper()

	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	repo := filepath.Join(parent, "api")
	clitest.Git(t, parent, "init", "--quiet", "api")
	clitest.Commit(t, repo, "init")

	second := filepath.Join(parent, "api-other")
	clitest.Git(t, repo, "worktree", "add", "--quiet", "-b", "other", second)

	return repo, second
}

func TestRepositoriesAsJSONListsTheWorktrees(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, second := repoWithWorktree(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "repositories", "--json")
	// Assert
	if err != nil {
		t.Fatalf("repositories --json: %v (%+v)", err, printed)
	}

	report := decodeRepositories(t, printed.Stdout)
	if report.Here.Dir != repo || report.Here.Root != repo {
		t.Errorf("here = %+v, want %s, the repository's root", report.Here, repo)
	}

	if len(report.Worktrees) != 2 || report.Worktrees[0].Dir != repo || report.Worktrees[0].State != "here" ||
		report.Worktrees[1].Dir != second || report.Worktrees[1].Branch != "other" {
		t.Errorf("worktrees = %+v, want this one here, then %s on other", report.Worktrees, second)
	}
}

func TestRepositoriesAsJSONSaysFavoritesCanBeKept(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, _ := repoWithWorktree(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "repositories", "--json")
	// Assert
	if err != nil {
		t.Fatalf("repositories --json: %v (%+v)", err, printed)
	}

	report := decodeRepositories(t, printed.Stdout)
	if report.Favorites == nil || len(report.Favorites) != 0 || !report.FavoritesKept {
		t.Errorf("favorites = %v, kept %v; want an empty list a store keeps", report.Favorites, report.FavoritesKept)
	}
}

func TestRepositoriesListsWhereItWorks(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, second := repoWithWorktree(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "repositories")
	// Assert
	if err != nil {
		t.Fatalf("repositories: %v (%+v)", err, printed)
	}

	lines := strings.Split(strings.TrimSpace(printed.Stdout), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "here") || !strings.Contains(lines[0], repo) ||
		!strings.HasPrefix(lines[2], "worktree") || !strings.Contains(lines[2], second) ||
		!strings.Contains(lines[2], "other") {
		t.Errorf("repositories printed:\n%s\nwant where it works, then each worktree with its branch", printed.Stdout)
	}
}

func TestRepositoriesOutsideARepositoryHasNoWorktrees(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "repositories", "--json")
	// Assert
	if err != nil {
		t.Fatalf("repositories --json: %v (%+v)", err, printed)
	}

	report := decodeRepositories(t, printed.Stdout)
	if report.Worktrees == nil || len(report.Worktrees) != 0 || report.Here.Root != "" {
		t.Errorf("outside a repository repositories --json printed:\n%s\nwant no root and an empty worktree list",
			printed.Stdout)
	}
}

func TestRepositoriesNotesADetachedLockedWorktree(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, second := repoWithWorktree(t)
	clitest.Git(t, second, "switch", "--quiet", "--detach")
	clitest.Git(t, repo, "worktree", "lock", second)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "repositories")
	// Assert
	if err != nil {
		t.Fatalf("repositories: %v (%+v)", err, printed)
	}

	lines := strings.Split(strings.TrimSpace(printed.Stdout), "\n")
	if len(lines) != 3 || !strings.Contains(lines[2], second) || !strings.Contains(lines[2], "(detached)") ||
		!strings.HasSuffix(lines[2], "locked") {
		t.Errorf("repositories printed:\n%s\nwant the second worktree detached and locked", printed.Stdout)
	}
}

func TestRepositoriesSaysFavoritesAreNotKept(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		home string
		args []string
	}{
		"in a dry run":          {home: `{}`, args: []string{"repositories", "--json", "--dry-run"}},
		"with no store to keep": {home: `{"store":{"disabled":true}}`, args: []string{"repositories", "--json"}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo, _ := repoWithWorktree(t)
			home := clitest.Home(t)
			clitest.WriteFile(t, clitest.Home(t), `{}`)
			clitest.WriteFile(t, home, tt.home)

			// Act
			printed, err := clitest.RunStreamsAt(t, clitest.Place{Dir: repo, Home: home}, clitest.UnusedPrompt(t),
				tt.args...)
			// Assert
			if err != nil {
				t.Fatalf("repositories: %v (%+v)", err, printed)
			}

			if report := decodeRepositories(t, printed.Stdout); report.FavoritesKept {
				t.Errorf("favorites_kept = true, want false %s", name)
			}
		})
	}
}

func TestRepositoriesWithAConfigurationItCannotReadFails(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, _ := repoWithWorktree(t)
	clitest.WriteFile(t, clitest.Home(t), `{`)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "repositories", "--json")

	// Assert
	if err == nil || printed.Stdout != "" {
		t.Errorf("repositories = %v, printed %q; want an error and nothing printed", err, printed.Stdout)
	}
}

// unreadableFavorites is a repository run from a home whose favorites are
// kept in a file that is not a database.
func unreadableFavorites(t *testing.T) clitest.Place {
	t.Helper()

	repo, _ := repoWithWorktree(t)
	home := clitest.Home(t)
	dir := storeDirIn(t, home)

	err := os.MkdirAll(dir, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(dir, "kept.db"), []byte("not a database\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return clitest.Place{Dir: repo, Home: home}
}

func TestRepositoriesWithFavoritesItCannotReadListsTheRestAndFails(t *testing.T) {
	t.Parallel()

	// Arrange
	where := unreadableFavorites(t)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "repositories")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "reading your favorites") {
		t.Errorf("repositories = %v, want it to say the favorites could not be read", err)
	}

	if !strings.HasPrefix(printed.Stdout, "here") || !strings.Contains(printed.Stdout, where.Dir) {
		t.Errorf("repositories printed:\n%s\nwant where it works listed all the same", printed.Stdout)
	}
}

func TestRepositoriesAsJSONWithFavoritesItCannotReadPrintsTheRestAndFails(t *testing.T) {
	t.Parallel()

	// Arrange
	where := unreadableFavorites(t)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "repositories", "--json")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "reading your favorites") {
		t.Errorf("repositories --json = %v, want it to say the favorites could not be read", err)
	}

	if report := decodeRepositories(t, printed.Stdout); report.Here.Dir != where.Dir {
		t.Errorf("repositories --json printed:\n%s\nwant where it works all the same", printed.Stdout)
	}
}

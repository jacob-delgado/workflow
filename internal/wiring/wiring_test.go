// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/gittest"
	"github.com/jacob-delgado/workflow/internal/jiracli"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tui"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// githubRemote is a remote on github.com that no test ever reaches.
const githubRemote = "git@github.com:example/repo.git"

// unnamedHostName is a host that names no forge, and unnamedHost a remote on
// it.
const (
	unnamedHostName = "git.example.com"
	unnamedHost     = "git@" + unnamedHostName + ":a/b.git"
)

// githubKind and gitlabKind are forge.kind naming GitHub and GitLab.
const (
	githubKind = "github"
	gitlabKind = "gitlab"
)

// featureBranch is the branch the git tests start.
const featureBranch = "feat/PROJ-1-x"

// keepGitUntranslated has the git a test starts write its messages in git's
// own words, whatever the developer's language: a test that reads git's
// reason must read it in one language.
func keepGitUntranslated(t *testing.T) {
	t.Helper()
	t.Setenv("LC_ALL", "C")
}

// git runs git in dir, failing the test if it fails, and returns what it
// printed.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()

	return gittest.Run(t, dir, args...)
}

// repository is a new repository on main with one commit.
func repository(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	git(t, dir, "init", "--quiet", "--initial-branch=main")
	git(t, dir, "config", "user.email", "test@example.com")
	git(t, dir, "config", "user.name", "Test")
	write(t, filepath.Join(dir, "README.md"), "hello\n", 0o600)
	git(t, dir, "add", "README.md")
	git(t, dir, "commit", "--quiet", "-m", "chore: start")

	return dir
}

// write writes a file, failing the test if it cannot. It holds
// syscall.ForkLock while the file is open: a program another test starts
// meanwhile would inherit the open file and hold it for writing until it
// execs, and running a script written here would then fail with "text file
// busy" before the script ran (golang.org/issue/22315).
func write(t *testing.T, path, contents string, mode os.FileMode) {
	t.Helper()

	syscall.ForkLock.Lock()
	err := os.WriteFile(path, []byte(contents), mode)
	syscall.ForkLock.Unlock()

	if err != nil {
		t.Fatal(err)
	}
}

// processEnvironment is the wiring's environment as this process holds it,
// which these tests set with t.Setenv; call it after setting what it reads.
// jira-cli's configuration is never the developer's own: unless a test sets
// $JIRA_CONFIG_FILE, it names a file no test makes, so a Jira token found
// nowhere is found nowhere on every machine.
func processEnvironment() wiring.Environment {
	home, _ := os.UserHomeDir()

	return wiring.Environment{Home: home, Getenv: withoutJiraCLI, StateDir: store.DefaultDir, LookPath: proc.LookPath}
}

// withoutJiraCLI is os.Getenv, but for $JIRA_CONFIG_FILE, which names a file
// no test makes unless a test set it.
func withoutJiraCLI(name string) string {
	if name == jiracli.ConfigVariable && os.Getenv(name) == "" {
		return filepath.Join(os.TempDir(), "workflow-wiring-tests-no-jira-cli", ".config.yml")
	}

	return os.Getenv(name)
}

// wired is the seams Environment.Deps builds over cfg and where in this
// process's environment, each service's token left to be found on first use.
func wired(t *testing.T, cfg config.Config, where wiring.Workspace, log *wiring.RequestLog) tui.Deps {
	t.Helper()

	deps, _ := processEnvironment().Deps(t.Context(), cfg, where, log)

	return deps
}

// drained reads every line of a program's output and reports how it ended.
func drained(output proc.Output) ([]string, error) {
	var lines []string

	for line := range output.Lines {
		lines = append(lines, line)
	}

	return lines, output.Wait()
}

func TestLocateFindsTheRepositoryFromAnywhereInIt(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	root := repository(t)
	git(t, root, "remote", "add", "origin", githubRemote)

	inside := filepath.Join(root, "docs")

	err := os.Mkdir(inside, 0o750)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	where := processEnvironment().Locate(t.Context(), inside)

	// Assert
	if where.Root != root || where.Remote != githubRemote {
		t.Errorf("Locate = %+v, want root %s and origin", where, root)
	}
}

func TestLocateOutsideARepositoryIsTheDirectoryItself(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	// macOS's temporary directory is under /var, a link to /private/var,
	// which Locate answers with.
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolving the temporary directory: %v", err)
	}

	// Act
	where := processEnvironment().Locate(t.Context(), outside)

	// Assert
	if where.Root != outside || where.Remote != "" {
		t.Errorf("Locate outside a repository = %+v, want the directory itself", where)
	}
}

// gitSeams are the git seams on a new repository, their git untranslated and
// writing drafts under drafts.
func gitSeams(t *testing.T) (seams.Git, string, string) {
	t.Helper()

	keepGitUntranslated(t)

	drafts := t.TempDir()
	t.Setenv("TMPDIR", drafts)

	root := repository(t)

	return wired(t, config.Default(), onOrigin(root, ""), nil).Git, root, drafts
}

func TestTheGitSeamsStartABranchFromMain(t *testing.T) {
	// Arrange
	repo, _, _ := gitSeams(t)

	// Act
	err := repo.CreateBranch(t.Context(), featureBranch, "main")
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}

	// Assert
	branch, err := repo.Branch(t.Context())
	if err != nil || branch.Name != featureBranch || branch.Base != mainBranch {
		t.Errorf("Branch = %+v, %v; want %s checked out, from main", branch, err, featureBranch)
	}
}

// The wiring holds no context of its own: a git seam runs git under the
// context it is asked under, so one asked for a page that has left stops.
func TestAGitSeamAskedUnderAnEndedContextIsCanceled(t *testing.T) {
	// Arrange
	repo, _, _ := gitSeams(t)
	ended, end := context.WithCancel(t.Context())
	end()

	// Act
	_, err := repo.Branch(ended)

	// Assert
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Branch under an ended context = %v, want %v", err, context.Canceled)
	}
}

func TestTheGitSeamsStageAndUnstageAChange(t *testing.T) {
	// Arrange
	repo, root, _ := gitSeams(t)
	write(t, filepath.Join(root, "new.go"), "package x\n", 0o600)

	change := onlyChange(t, repo)

	// Act: stage it
	err := repo.Stage(t.Context(), change)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	// Assert: it is staged
	if staged := onlyChange(t, repo); !staged.IsStaged() {
		t.Errorf("after Stage, %+v is not staged", staged)
	}

	// Act: unstage it
	err = repo.Unstage(t.Context(), change)
	if err != nil {
		t.Fatalf("Unstage: %v", err)
	}

	// Assert: it is no longer staged
	if unstaged := onlyChange(t, repo); unstaged.IsStaged() {
		t.Errorf("after Unstage, %+v is still staged", unstaged)
	}
}

func TestTheGitSeamsDiscardAChange(t *testing.T) {
	cases := map[string]bool{"an untracked file": false, "a staged new file": true}

	for name, stageFirst := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			repo, root, _ := gitSeams(t)
			write(t, filepath.Join(root, "new.go"), "package x\n", 0o600)

			if stageFirst {
				err := repo.Stage(t.Context(), onlyChange(t, repo))
				if err != nil {
					t.Fatalf("Stage: %v", err)
				}
			}

			// Act
			err := repo.Discard(t.Context(), onlyChange(t, repo))

			// Assert
			changes, readErr := repo.Changes(t.Context())
			if err != nil || readErr != nil || len(changes) != 0 {
				t.Errorf("Discard = %v; changes after = %+v, %v; want none", err, changes, readErr)
			}
		})
	}
}

func TestTheGitSeamsCommitWhatIsStagedAndLeaveNoMessageBehind(t *testing.T) {
	// Arrange
	repo, root, drafts := gitSeams(t)
	write(t, filepath.Join(root, "new.go"), "package x\n", 0o600)

	err := repo.Stage(t.Context(), onlyChange(t, repo))
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	// Act
	output, err := repo.Commit(t.Context(), "feat: add x\n\nWhy.\n")
	if err != nil {
		t.Fatalf("Commit did not start: %v", err)
	}

	lines, err := drained(output)
	// Assert
	if err != nil {
		t.Fatalf("Commit: %v (%q)", err, lines)
	}

	if subject := git(t, root, "log", "-1", "--format=%s"); subject != "feat: add x" {
		t.Errorf("committed %q, want the message given", subject)
	}

	left, _ := filepath.Glob(filepath.Join(drafts, "workflow-commit-*"))
	if len(left) != 0 {
		t.Errorf("the message file outlived the commit: %q", left)
	}
}

func TestTheGitSeamsReportAPushGitRefuses(t *testing.T) {
	// Arrange
	repo, _, _ := gitSeams(t)

	err := repo.CreateBranch(t.Context(), featureBranch, "main")
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}

	// Act
	push, err := repo.Push(t.Context(), featureBranch)
	if err != nil {
		t.Fatalf("Push did not start: %v", err)
	}

	lines, err := drained(push)

	// Assert
	// With no origin a push fails, through git, with git's reason.
	if err == nil || !strings.Contains(strings.Join(lines, "\n"), "origin") {
		t.Errorf("Push ended %v saying %q, want git's refusal naming origin", err, lines)
	}
}

func TestTheGitSeamsFinishAMergedBranch(t *testing.T) {
	// Arrange
	repo, root, _ := gitSeams(t)

	origin := filepath.Join(t.TempDir(), "origin.git")
	git(t, root, "clone", "--quiet", "--bare", root, origin)
	git(t, root, "remote", "add", "origin", origin)
	git(t, root, "fetch", "--quiet", "origin")
	git(t, root, "branch", "--quiet", "--set-upstream-to=origin/main", "main")

	err := repo.CreateBranch(t.Context(), featureBranch, "main")
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}

	// Act
	err = repo.Finish(t.Context(), gitrepo.Finishing{Branch: featureBranch, Base: mainBranch, Remote: "origin"})
	// Assert
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}

	if current := git(t, root, "branch", "--show-current"); current != "main" {
		t.Errorf("on %q after the finish, want main", current)
	}

	if left := git(t, root, "branch", "--list", featureBranch); left != "" {
		t.Errorf("the finished branch is still there: %q", left)
	}
}

func TestAFinishWhosePullGitRefusesKeepsTheBranchAndGitsReason(t *testing.T) {
	// Arrange
	repo, root, _ := gitSeams(t)

	err := repo.CreateBranch(t.Context(), featureBranch, "main")
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}

	// Act
	err = repo.Finish(t.Context(), gitrepo.Finishing{Branch: featureBranch, Base: mainBranch, Remote: "origin"})

	// Assert
	// There is no origin to pull from, so git refuses the pull. Only a run
	// streamed through proc.Start answers to ErrExitStatus; its output is the
	// reason.
	if !errors.Is(err, proc.ErrExitStatus) || !strings.Contains(err.Error(), "does not appear to be a git repository") {
		t.Errorf("Finish = %v, want the pull's failure status and git's reason", err)
	}

	if kept := git(t, root, "branch", "--list", featureBranch); kept == "" {
		t.Error("the branch was deleted although its base did not catch up")
	}
}

// onlyChange is the one change in the work tree.
func onlyChange(t *testing.T, repo seams.Git) gitrepo.Change {
	t.Helper()

	changes, err := repo.Changes(t.Context())
	if err != nil || len(changes) != 1 {
		t.Fatalf("Changes = %+v, %v; want one", changes, err)
	}

	return changes[0]
}

func TestACommitThatCannotWriteItsMessageSaysWhy(t *testing.T) {
	// Arrange
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

	repo := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).Git

	// Act
	_, err := repo.Commit(t.Context(), "feat: x\n")

	// Assert
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "writing the commit message") {
		t.Errorf("Commit = %v, want the message file's failure", err)
	}
}

func TestACommitGitCannotRunLeavesNoMessageBehind(t *testing.T) {
	// Arrange
	drafts := t.TempDir()
	t.Setenv("TMPDIR", drafts)
	t.Setenv("PATH", t.TempDir())

	repo := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).Git

	// Act
	_, err := repo.Commit(t.Context(), "feat: x\n")

	// Assert
	if !errors.Is(err, proc.ErrNotFound) || !strings.Contains(err.Error(), "starting git commit") {
		t.Errorf("Commit = %v, want git's failure to start", err)
	}

	left, _ := filepath.Glob(filepath.Join(drafts, "*"))
	if len(left) != 0 {
		t.Errorf("the message file outlived a commit that never started: %q", left)
	}
}

func TestAFetchGitCannotRunSaysGitWasNotFound(t *testing.T) {
	// Arrange
	t.Setenv("PATH", t.TempDir())

	repo := wired(t, config.Default(), onOrigin(t.TempDir(), ""), nil).Git

	// Act
	err := repo.Fetch(t.Context())

	// Assert
	if !errors.Is(err, proc.ErrNotFound) {
		t.Errorf("Fetch = %v, want git's failure to start", err)
	}
}

func TestTheForgeSeamRetriesAfterAFailedConnection(t *testing.T) {
	// Arrange
	// The keychain keeps no token for the host and no gh is installed, so
	// each connection fails; the keychain records each time it is asked.
	keepGitUntranslated(t)

	dir := t.TempDir()
	t.Setenv("PATH", dir)

	held, system := macOSHolding(map[string]string{})
	process := processEnvironment()
	process.Keychain = system

	deps, _ := process.Deps(t.Context(), config.Config{Forge: config.Forge{Kind: githubKind}},
		onOrigin(dir, githubRemote), nil)
	forgeSeam := deps.Forge

	// Act
	_, _, first := forgeSeam.FindPullRequest(t.Context(), featureBranch)
	_, _, second := forgeSeam.FindPullRequest(t.Context(), featureBranch)

	// Assert
	if first == nil || second == nil {
		t.Fatalf("both lookups should fail without a token: %v, %v", first, second)
	}

	if asked := held.services(); strings.Count(strings.Join(asked, "\n"), "workflow-forge github.com") != 2 {
		t.Errorf("the keychain was asked for %q, want a second attempt rather than a cached failure", asked)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

// Where a keychain keeps credentials, doctor --online reaches the forge with
// the keychain item for its host alone: GitHub's variables, `gh auth token`
// and forge.token are never read or run. With no item for the host, gh or
// glab carries the check with its own login where it is installed.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// keepingProbesAlone is a Secret Service whose every item but the probe's
// holds nothing: a store and a clear succeed, and a lookup answers the probe
// with what it stored and anything else as secret-tool answers an item it
// does not hold.
func keepingProbesAlone() keychain.Platform {
	var stored string

	run := func(_ context.Context, program proc.Command, input []byte) ([]byte, error) {
		switch {
		case program.Args[0] == store:
			stored = string(input)
		case program.Args[0] == lookup && slices.Contains(program.Args, "workflow-probe"):
			return []byte(stored), nil
		case program.Args[0] == lookup:
			return nil, &proc.ExitError{Program: program.Name, Code: 1}
		}

		return nil, nil
	}

	return linuxWith(run, true)
}

// ghSignedIn puts git and a gh on PATH where gh prints a token and creates
// a file as it runs, and returns that file's path, for a test that asserts gh
// was never reached.
func ghSignedIn(t *testing.T) string {
	t.Helper()

	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("these tests need git: %v", err)
	}

	dir := clitest.ProgramsOf(t)

	err = os.Symlink(gitPath, filepath.Join(dir, "git"))
	if err != nil {
		t.Fatalf("linking git: %v", err)
	}

	ran := filepath.Join(t.TempDir(), "gh-ran")
	clitest.WriteExecutable(t, filepath.Join(dir, "gh"), "#!/bin/sh\n: >'"+ran+"'\necho gh-forge-token-3333\n", 0o755)
	clitest.SetVariable(t, "PATH", dir)

	return ran
}

func TestDoctorOnlineUnderTheKeychainWithNoItemAsksThroughGhsOwnLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := clitest.RepoWithRemote(t, githubSSHRemote)
	clitest.WriteFile(t, clitest.Home(t), `{"forge": {"token": "file-forge-token-2222"}}`)
	clitest.SetVariable(t, "GITHUB_TOKEN", "variable-forge-token-1111")
	clitest.FakeGh(t, clitest.GhResponses{})
	where := clitest.Place{Dir: dir, Home: clitest.Home(t), Keychain: keepingProbesAlone()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	if row := credentialRow(printed.Stdout, "forge"); row != octoThroughGh {
		t.Errorf("doctor's forge row = %q, want it asked through gh's own login:\n%s", row, printed.Stdout)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, "forge-token-") {
		t.Errorf("doctor showed a token:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorOnlineUnderTheKeychainShowsNothingGhPrinted(t *testing.T) {
	t.Parallel()

	// Arrange
	// A gh that answers with a token rather than an HTTP response.
	dir := clitest.RepoWithRemote(t, githubSSHRemote)
	clitest.WriteFile(t, clitest.Home(t), `{"messaging": {"kind": "slack"}}`)
	ran := ghSignedIn(t)
	where := clitest.Place{Dir: dir, Home: clitest.Home(t), Keychain: keepingProbesAlone()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	_, statErr := os.Stat(ran)
	if statErr != nil {
		t.Errorf("doctor never asked gh (%v)", statErr)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, "forge-token") {
		t.Errorf("doctor showed what gh printed:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorOnlineUnderTheKeychainWithNoForgeCLISaysHowToKeepAToken(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := clitest.RepoWithRemote(t, "git@gitlab.com:group/proj.git")
	clitest.WriteFile(t, clitest.Home(t), `{"messaging": {"kind": "slack"}}`)
	pathWithOnlyGit(t)
	where := clitest.Place{Dir: dir, Home: clitest.Home(t), Keychain: keepingProbesAlone()}

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	want := "none in the keychain — keep one with `workflow secret set forge gitlab.com`, " +
		"or install glab and run `glab auth login`"
	if row := credentialRow(printed.Stdout, "forge"); row != want {
		t.Errorf("doctor's forge row = %q, want %q:\n%s", row, want, printed.Stdout)
	}
}

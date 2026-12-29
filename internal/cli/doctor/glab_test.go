// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// gitlabSSHRemote is a GitLab origin written as an SSH remote.
const gitlabSSHRemote = "git@gitlab.com:group/proj.git"

// tanukiThroughGlab and octoThroughGh are the forge rows of the users the
// fake glab and gh answer for, each carrying the check with its own login,
// with no word of a token's scopes.
const (
	tanukiThroughGlab = "authenticates as tanuki (through glab's own login)"
	octoThroughGh     = "authenticates as octo (through gh's own login)"
)

// toolingRow is the Tooling section's line for a program, or empty.
func toolingRow(output, program string) string {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), program+" ") {
			return line
		}
	}

	return ""
}

// gitAndGlab puts git and a fake glab on PATH, and nothing else.
func gitAndGlab(t *testing.T) {
	t.Helper()

	pathWithOnlyGit(t)
	clitest.FakeGlab(t)
}

func TestDoctorReportsGlabBesideGh(t *testing.T) {
	t.Parallel()

	// Arrange
	gitAndGlab(t)

	// Act
	output, _ := clitest.Run(t, t.TempDir(), "doctor")

	// Assert
	if row := toolingRow(output, "glab"); !strings.Contains(row, "found") || strings.Contains(row, "not found") {
		t.Errorf("the glab row = %q, want it found:\n%s", row, output)
	}

	if row := toolingRow(output, "gh"); !strings.Contains(row, "not found") {
		t.Errorf("the gh row = %q, want it listed as not found:\n%s", row, output)
	}
}

func TestDoctorJSONListsGlab(t *testing.T) {
	t.Parallel()

	// Arrange
	gitAndGlab(t)

	// Act
	output, _ := clitest.Run(t, t.TempDir(), "doctor", "--json")

	// Assert
	tooling, _ := decodeReport(t, output)["tooling"].([]any)
	for _, entry := range tooling {
		if fact, _ := entry.(map[string]any); fact["name"] == "glab" {
			if fact["found"] != true {
				t.Errorf("the glab row = %v, want found", fact)
			}

			return
		}
	}

	t.Errorf("doctor --json lists no glab among %v", tooling)
}

func TestDoctorSaysForgeCLIHasNoGlabToGoThrough(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := forgeCLIRepository(t, gitlabSSHRemote)
	pathWithOnlyGit(t)

	// Act
	output, _ := clitest.Run(t, dir, "doctor")

	// Assert
	if row := toolingRow(output, "glab"); !strings.Contains(row, "forge.cli is on") {
		t.Errorf("the glab row = %q, want it to say forge.cli has nothing to go through:\n%s", row, output)
	}
}

func TestDoctorOnlineWithNoGitLabTokenAsksThroughGlabsOwnLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	// No token is set anywhere, and forge.cli is off: glab, installed, carries
	// the check all the same.
	dir := clitest.RepoWithRemote(t, gitlabSSHRemote)
	clitest.WriteConfigFor(t, clitest.Home(t), clitest.WorkingJira(t))
	gitAndGlab(t)

	// Act
	output, err := clitest.Run(t, dir, "doctor", "--online")

	// Assert
	if row := credentialRow(output, "forge"); err != nil || row != tanukiThroughGlab {
		t.Errorf("doctor --online = %v, the forge's row %q; want %q:\n%s", err, row, tanukiThroughGlab, output)
	}
}

func TestDoctorOnlineWarnsATokenThatCannotWriteToGitLab(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := forgeCLIRepository(t, gitlabSSHRemote)
	clitest.FakeGlabWithScopes(t, `{"scopes":["read_api","read_user"]}`)

	// Act
	output, err := clitest.Run(t, dir, "doctor", "--online")
	// Assert
	if err != nil {
		t.Errorf("doctor --online = %v, want a token that reads to pass with a warning", err)
	}

	if !strings.Contains(output, "can read but not write: it has read_api, not api") {
		t.Errorf("doctor --online does not warn of a read-only token:\n%s", output)
	}
}

func TestDoctorOnlineSaysNothingOfAScopeItCannotRead(t *testing.T) {
	t.Parallel()

	// Each case is GitLab's answer about the token's scopes.
	cases := map[string]string{
		"none listed":          `{}`,
		"an answer not parsed": `not json`,
	}

	for name, scopes := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := forgeCLIRepository(t, gitlabSSHRemote)
			clitest.FakeGlabWithScopes(t, scopes)

			// Act
			output, err := clitest.Run(t, dir, "doctor", "--online")
			// Assert
			if err != nil {
				t.Errorf("doctor --online = %v, want a token whose scopes cannot be read to pass", err)
			}

			if row := credentialRow(output, "forge"); row != tanukiThroughGlab {
				t.Errorf("doctor's forge row = %q, want who the token is and nothing of its scopes:\n%s", row, output)
			}
		})
	}
}

func TestDoctorOnlineWarnsAGitLabTokenThatCannotUseTheAPI(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := forgeCLIRepository(t, gitlabSSHRemote)
	clitest.FakeGlabWithScopes(t, `{"scopes":["read_user"]}`)

	// Act
	output, _ := clitest.Run(t, dir, "doctor", "--online")

	// Assert
	if !strings.Contains(output, "cannot use the API: it has read_user, not api") {
		t.Errorf("doctor --online does not warn of a token without API access:\n%s", output)
	}
}

func TestDoctorOnlineSaysNothingOfATokenThatCanWriteToGitLab(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := forgeCLIRepository(t, gitlabSSHRemote)
	clitest.FakeGlabWithScopes(t, `{"scopes":["api","read_user"]}`)

	// Act
	output, err := clitest.Run(t, dir, "doctor", "--online")
	// Assert
	if err != nil {
		t.Errorf("doctor --online = %v, want a token with the api scope to pass", err)
	}

	if row := credentialRow(output, "forge"); row != tanukiThroughGlab {
		t.Errorf("doctor's forge row = %q, want who the token is and no warning of its scopes:\n%s", row, output)
	}
}

func TestDoctorSaysWhatGlabCarriesWhenForgeCLIIsOff(t *testing.T) {
	t.Parallel()

	// Arrange
	// The repository is on GitLab with forge.cli off, so a missing glab costs
	// only what it would carry with no token found, or were forge.cli on.
	dir := clitest.RepoWithRemote(t, gitlabSSHRemote)
	clitest.WriteFile(t, clitest.Home(t), completeConfig)
	pathWithOnlyGit(t)

	// Act
	output, _ := clitest.Run(t, dir, "doctor")

	// Assert
	row := toolingRow(output, "glab")
	if !strings.Contains(row, "carries GitLab calls with its own login where no token is found, or forge.cli is on") ||
		strings.Contains(row, "forge.cli is on, so") {
		t.Errorf("the glab row = %q, want what glab carries with no token or forge.cli on:\n%s", row, output)
	}
}

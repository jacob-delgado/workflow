// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/report"
)

// workingBranch is a branch with a base to finish onto, one commit pushed
// and one not.
func workingBranch() gitrepo.Branch {
	return gitrepo.Branch{
		Name: "feat/PROJ-7-redact", Head: "b2", Upstream: "origin/feat/PROJ-7-redact", BaseRemote: "origin",
		Base: "origin/main", Ahead: 1,
		Commits: []gitrepo.Commit{{Hash: "a1", Subject: "feat: one"}, {Hash: "b2", Subject: "feat: two"}},
	}
}

func TestABranchMarksTheCommitsItsUpstreamLacks(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.Branch(workingBranch())

	// Assert
	if len(shaped.Commits) != 2 || shaped.Commits[0].Unpushed || !shaped.Commits[1].Unpushed {
		t.Errorf("commits = %+v, want a1 pushed and b2 unpushed", shaped.Commits)
	}
}

func TestABranchWithABaseSaysHowItIsFinished(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.Branch(workingBranch())

	// Assert
	if shaped.FinishCommands == nil || len(*shaped.FinishCommands) != 3 {
		t.Errorf("finish commands = %v, want the three a finish runs", shaped.FinishCommands)
	}
}

func TestABranchWithNothingToFinishOntoSaysNoFinish(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*gitrepo.Branch){
		"detached":  func(branch *gitrepo.Branch) { branch.Detached = true },
		"unnamed":   func(branch *gitrepo.Branch) { branch.Name = "" },
		"with base": func(branch *gitrepo.Branch) { branch.Base = "" },
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			branch := workingBranch()
			change(&branch)

			// Act
			shaped := report.Branch(branch)

			// Assert
			if shaped.FinishCommands != nil {
				t.Errorf("finish commands = %v, want none", *shaped.FinishCommands)
			}
		})
	}
}

func TestABranchLinkedByHandSaysWhereItsIssueLives(t *testing.T) {
	t.Parallel()

	// Arrange
	branch := workingBranch()
	branch.IssueLink = "42"

	// Act
	shaped := report.Branch(branch)

	// Assert
	if shaped.IssueLinkTracker == nil || *shaped.IssueLinkTracker != api.IssueTrackerForge {
		t.Errorf("link tracker = %v, want the forge's", shaped.IssueLinkTracker)
	}
}

func TestABranchNeverLinkedNamesNoTracker(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.Branch(workingBranch())

	// Assert
	if shaped.IssueLinkTracker != nil {
		t.Errorf("link tracker = %v, want none", *shaped.IssueLinkTracker)
	}
}

func TestABranchStoppedMidRebaseSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	branch := workingBranch()
	branch.Operation, branch.Rebasing = gitrepo.OperationRebase, branch.Name

	// Act
	shaped := report.Branch(branch)

	// Assert
	if shaped.Operation != api.GitOperationRebase || shaped.Rebasing != branch.Name {
		t.Errorf("operation = %q rebasing %q, want a rebase of %s", shaped.Operation, shaped.Rebasing, branch.Name)
	}
}

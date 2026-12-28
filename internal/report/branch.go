// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"slices"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
)

// Branch is the checked-out branch and its commits in the API's shape, each
// commit marked unpushed where the branch's upstream lacks it: what GET
// /api/branch answers, and what a write to the branch answers once it lands.
func Branch(branch gitrepo.Branch) api.Branch {
	unpushed := branch.Unpushed()

	commits := make([]api.Commit, 0, len(branch.Commits))
	for _, commit := range branch.Commits {
		commits = append(commits, api.Commit{
			Hash: commit.Hash, Subject: commit.Subject, Unpushed: slices.Contains(unpushed, commit),
		})
	}

	return api.Branch{
		IssueLink:        branch.IssueLink,
		IssueLinkTracker: linkTracker(branch.IssueLink),
		FinishCommands:   finishCommands(branch),
		Name:             branch.Name,
		Detached:         branch.Detached,
		Head:             branch.Head,
		Upstream:         branch.Upstream,
		PushRemote:       branch.PushRemote,
		BaseRemote:       branch.BaseRemote,
		Ahead:            branch.Ahead,
		Behind:           branch.Behind,
		Uncounted:        branch.Uncounted,
		Base:             branch.Base,
		Commits:          commits,
		Operation:        gitOperation(branch.Operation),
		Rebasing:         branch.Rebasing,
	}
}

// gitOperation is a stopped operation in the API's words. A map, not a
// switch, so gobco sees no arm it can never reach, and exhaustive keeps it
// complete.
func gitOperation(operation gitrepo.Operation) api.GitOperation {
	return map[gitrepo.Operation]api.GitOperation{
		gitrepo.OperationNone:       api.GitOperationNone,
		gitrepo.OperationRebase:     api.GitOperationRebase,
		gitrepo.OperationMerge:      api.GitOperationMerge,
		gitrepo.OperationCherryPick: api.GitOperationCherryPick,
		gitrepo.OperationRevert:     api.GitOperationRevert,
	}[operation]
}

// finishCommands are the commands finishing branch runs, or nil for one with
// no branch or no base to finish onto.
func finishCommands(branch gitrepo.Branch) *[]string {
	if branch.Detached || branch.Name == "" || branch.BaseName() == "" {
		return nil
	}

	commands := branch.Finishing().Commands()

	return &commands
}

// linkTracker is where the issue a branch was linked to lives, or nil for a
// branch never linked.
func linkTracker(link string) *api.IssueTracker {
	if link == "" {
		return nil
	}

	tracker := TrackerOf(jira.Key(link))

	return &tracker
}

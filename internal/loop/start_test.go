// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package loop_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
)

// errStartRead is a read a start of work makes that failed.
var errStartRead = errors.New("read failed")

// startedIssue is the story a start of work names its branch for, and
// baseRemote the remote its base is read on.
const (
	startedIssue jira.Key = issueKey
	baseRemote            = "origin"
)

// startSeams reads PROJ-7, a story, with only main among the branches, on a
// checked-out branch whose base is origin/main.
func startSeams() loop.StartSeams {
	return loop.StartSeams{
		Issue: func(context.Context, jira.Key) (jira.IssueDetail, error) {
			return jira.IssueDetail{Issue: jira.Issue{Key: startedIssue, Type: "Story", Summary: "Redact tokens"}}, nil
		},
		Branches: func(context.Context) ([]string, error) { return []string{targetBase}, nil },
		Branch: func(context.Context) (gitrepo.Branch, error) {
			return gitrepo.Branch{Name: targetBase, Base: originMain, BaseRemote: baseRemote}, nil
		},
		Naming: convention.DefaultBranchNaming(),
	}
}

func TestAStartIsPlannedFromTheBaseFetchedFirst(t *testing.T) {
	t.Parallel()

	// Act
	plan, err := loop.PlanStart(t.Context(), startSeams(), startedIssue, loop.StartOptions{Fetch: true})

	// Assert
	if err != nil || plan.Key != issueKey || plan.Name == "" || plan.Base != originMain ||
		plan.Remote != baseRemote || !plan.Fetch {
		t.Errorf("plan = %+v, %v; want PROJ-7's branch off origin/main, fetched first", plan, err)
	}
}

func TestAStartNotAskedToFetchFetchesNothing(t *testing.T) {
	t.Parallel()

	// Act
	plan, err := loop.PlanStart(t.Context(), startSeams(), startedIssue, loop.StartOptions{Fetch: false})

	// Assert
	if err != nil || plan.Base != originMain || plan.Fetch {
		t.Errorf("plan = %+v, %v; want off origin/main with no fetch", plan, err)
	}
}

func TestAStartOfABranchThereAlreadyIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := startSeams()
	name := seams.Naming.Name("Story", string(startedIssue), "Redact tokens")
	seams.Branches = func(context.Context) ([]string, error) { return []string{targetBase, name}, nil }

	// Act
	_, err := loop.PlanStart(t.Context(), seams, startedIssue, loop.StartOptions{})

	// Assert
	if !errors.Is(err, loop.ErrBranchExists) {
		t.Errorf("err = %v, want ErrBranchExists", err)
	}
}

func TestAStartWithNoBaseFetchesNothingAndStartsFromHead(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := startSeams()
	seams.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errStartRead }

	// Act
	plan, err := loop.PlanStart(t.Context(), seams, startedIssue, loop.StartOptions{Fetch: true, Worktree: true})

	// Assert
	if err != nil || plan.Base != "" || plan.Fetch || !plan.Worktree {
		t.Errorf("plan = %+v, %v; want no base, no fetch, in a worktree", plan, err)
	}
}

func TestAStartWhoseIssueCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := startSeams()
	seams.Issue = func(context.Context, jira.Key) (jira.IssueDetail, error) { return jira.IssueDetail{}, errStartRead }

	// Act
	_, err := loop.PlanStart(t.Context(), seams, startedIssue, loop.StartOptions{})

	// Assert
	if !errors.Is(err, errStartRead) {
		t.Errorf("err = %v, want the issue's read failure", err)
	}
}

func TestAStartWhoseBranchesCannotBeListedIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	seams := startSeams()
	seams.Branches = func(context.Context) ([]string, error) { return nil, errStartRead }

	// Act
	_, err := loop.PlanStart(t.Context(), seams, startedIssue, loop.StartOptions{})

	// Assert
	if !errors.Is(err, errStartRead) {
		t.Errorf("err = %v, want the branch list's failure", err)
	}
}

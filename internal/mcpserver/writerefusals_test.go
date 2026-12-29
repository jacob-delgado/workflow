// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
)

func TestBranchStartFetchesFirstWhenAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	session := serve(t, writingDeps(made))

	// Act
	result := call(t, session, toolBranchStart, map[string]any{keyArg: string(issueKey), fetchArg: true})

	// Assert
	if !slices.Equal(made.made, []string{fetchArg, "branch feat/PROJ-7-redact-tokens from origin/main"}) {
		t.Errorf("branch_start --fetch made %v (failure %q), want a fetch, then the branch", made.made, failure(result))
	}
}

func TestBranchStartWhoseFetchFailsMakesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := writingDeps(made)
	deps.Git.Fetch = func(context.Context) error { return errWrite }
	session := serve(t, deps)

	// Act
	result := call(t, session, toolBranchStart, map[string]any{keyArg: string(issueKey), fetchArg: true})

	// Assert
	if !strings.Contains(failure(result), "the base remote could not be fetched") || len(made.made) != 0 {
		t.Errorf("branch_start whose fetch failed: %q, made %v; want it refused unmade", failure(result), made.made)
	}
}

func TestBranchStartOfABranchThereAlreadyIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := writingDeps(made)
	deps.Git.Branches = func(context.Context) ([]string, error) {
		return []string{mainBranch, startedBranch}, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolBranchStart, map[string]any{keyArg: string(issueKey)})

	// Assert
	if !strings.Contains(failure(result), "a branch for this issue already exists") || len(made.made) != 0 {
		t.Errorf("branch_start of a branch there already: %q, made %v; want it refused", failure(result), made.made)
	}
}

func TestBranchStartWhoseIssueCannotBeReadFails(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := writingDeps(&writes{})
	deps.Jira.Issue = func(context.Context, jira.Key) (jira.IssueDetail, error) { return jira.IssueDetail{}, errWrite }
	session := serve(t, deps)

	// Act
	result := call(t, session, toolBranchStart, map[string]any{keyArg: string(issueKey)})

	// Assert
	if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
		t.Errorf("branch_start whose issue could not be read: %q, want a failure naming no host", told)
	}
}

func TestBranchStartWithNoBaseSaysItStartsFromHead(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := writingDeps(&writes{})
	deps.DryRun = true
	deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{Name: mainBranch}, nil }
	session := serve(t, deps)

	// Act
	result := call(t, session, toolBranchStart, map[string]any{keyArg: string(issueKey), fetchArg: true})

	// Assert
	said := structured[wrote](t, result).Said
	if !strings.Contains(said, "from HEAD") || strings.Contains(said, fetchArg) {
		t.Errorf("branch_start with no base says %q (failure %q), want it from HEAD, unfetched", said, failure(result))
	}
}

func TestBranchStartFetchingSaysSoFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := writingDeps(&writes{})
	deps.DryRun = true
	session := serve(t, deps)

	// Act
	result := call(t, session, toolBranchStart, map[string]any{keyArg: string(issueKey), fetchArg: true})

	// Assert
	if said := structured[wrote](t, result).Said; !strings.HasPrefix(said, "dry run: would fetch origin, then ") {
		t.Errorf("branch_start --fetch says %q (failure %q), want the fetch first", said, failure(result))
	}
}

func TestStatusChangeToAStatusNotOfferedNamesThoseThatAre(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	session := serve(t, writingDeps(made))

	// Act
	result := call(t, session, toolStatusChange, map[string]any{keyArg: string(issueKey), statusArg: statusDone})

	// Assert
	_, quoted, marked := strings.Cut(failure(result), "untrusted")
	if !marked || !strings.Contains(quoted, statusInProgress) || len(made.made) != 0 {
		t.Errorf("a move to Done failed %q, made %v; want it refused, naming In Progress as untrusted",
			failure(result), made.made)
	}
}

func TestStatusChangeThatAsksForFieldsIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := writingDeps(made)
	deps.Jira.Transitions = func(context.Context, jira.Key) ([]jira.Transition, error) {
		return []jira.Transition{{ID: "31", Name: "Resolve", ToStatus: statusDone, Fields: []jira.Field{{
			ID: "resolution", Name: "Resolution", Kind: jira.FieldOption,
		}}}}, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolStatusChange, map[string]any{keyArg: string(issueKey), statusArg: statusDone})

	// Assert
	if told := failure(result); !strings.Contains(told, "Resolution") || len(made.made) != 0 {
		t.Errorf("a move asking for fields failed %q, made %v; want it refused, naming them", told, made.made)
	}
}

func TestStatusChangeWhoseMovesCannotBeReadFails(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := writingDeps(&writes{})
	deps.Jira.Transitions = func(context.Context, jira.Key) ([]jira.Transition, error) { return nil, errWrite }
	session := serve(t, deps)

	// Act
	result := call(t, session, toolStatusChange, map[string]any{keyArg: string(issueKey), statusArg: statusDone})

	// Assert
	if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
		t.Errorf("a move whose moves could not be read failed %q, want a failure naming no host", told)
	}
}

// Even where a write may reach a forge issue, no forge keeps a worklog.
func TestWorklogOnAForgeIssueIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := writingDeps(made)
	deps.ForgeIssues = true
	session := serve(t, deps)

	// Act
	result := call(t, session, toolWorklog, map[string]any{keyArg: "42", durationArg: "2h"})

	// Assert
	if !strings.Contains(failure(result), "only a Jira issue keeps a worklog") || len(made.made) != 0 {
		t.Errorf("a worklog on #42 failed %q, made %v; want it refused", failure(result), made.made)
	}
}

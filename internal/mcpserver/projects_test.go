// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/gitrepo"
)

// otherProjectsIssue is an issue of a project no write was given.
const otherProjectsIssue = "OTHER-9"

// A write reaches only an issue of a project the session was given, so
// text read anywhere cannot be written somewhere the one who planted an
// instruction can read it.
func TestEveryIssueWriteRefusesAnIssueOfAProjectNotGiven(t *testing.T) {
	t.Parallel()

	for name, each := range everyWrite() {
		if name == toolBranchStart {
			continue
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			session := serve(t, writingDeps(made))

			args := maps.Clone(each.args)
			args[keyArg] = otherProjectsIssue

			// Act
			result := call(t, session, each.tool, args)

			// Assert
			if !strings.Contains(failure(result), "--project") || len(made.made) != 0 {
				t.Errorf("%s of %s: %q, made %v; want it refused, naming --project", each.tool, otherProjectsIssue,
					failure(result), made.made)
			}
		})
	}
}

func TestAnIssueWriteWithNoProjectGivenIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := writingDeps(made)
	deps.Projects = nil
	session := serve(t, deps)

	// Act
	result := call(t, session, toolComment, map[string]any{keyArg: string(issueKey), textArg: onIt})

	// Assert
	if !strings.Contains(failure(result), "--project") || len(made.made) != 0 {
		t.Errorf("issue_comment with no project given: %q, made %v; want it refused", failure(result), made.made)
	}
}

func TestPullRequestOpenForAnIssueOfAProjectNotGivenPushesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := openingDeps(made)
	opening := deps.Git.Branch
	deps.Git.Branch = func(ctx context.Context) (gitrepo.Branch, error) {
		branch, err := opening(ctx)
		branch.Name = "feat/" + otherProjectsIssue + "-redact"

		return branch, err
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	if !strings.Contains(failure(result), "--project") || slices.ContainsFunc(made.made, opensOrPushes) {
		t.Errorf("pull_request_open for %s: %q, made %v; want it refused unpushed", otherProjectsIssue,
			failure(result), made.made)
	}
}

// opensOrPushes reports a write that pushed a branch or opened a pull
// request.
func opensOrPushes(made string) bool {
	return strings.HasPrefix(made, "push ") || strings.HasPrefix(made, "open ")
}

// forgeIssue is an issue of the repository's forge.
const forgeIssue = "#1"

// A write reaches a forge issue, which on a public repository anyone reads,
// only where the session was given forge issues, so text read from Jira or
// a check's log cannot be posted where the whole internet reads it.
func TestEveryIssueWriteRefusesAForgeIssueUnlessGiven(t *testing.T) {
	t.Parallel()

	for name, each := range everyWrite() {
		if name == toolBranchStart {
			continue
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			session := serve(t, writingDeps(made))

			args := maps.Clone(each.args)
			args[keyArg] = forgeIssue

			// Act
			result := call(t, session, each.tool, args)

			// Assert
			if !strings.Contains(failure(result), "--forge-issues") || len(made.made) != 0 {
				t.Errorf("%s of %s: %q, made %v; want it refused, naming --forge-issues", each.tool, forgeIssue,
					failure(result), made.made)
			}
		})
	}
}

func TestAForgeIssueWriteIsMadeWhereForgeIssuesAreGiven(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := writingDeps(made)
	deps.ForgeIssues = true
	session := serve(t, deps)

	// Act
	result := call(t, session, toolComment, map[string]any{keyArg: forgeIssue, textArg: onIt})

	// Assert
	if failure(result) != "" || !slices.Equal(made.made, []string{"comment " + forgeIssue + ": " + onIt}) {
		t.Errorf("issue_comment on %s with forge issues given: %q, made %v; want it made", forgeIssue,
			failure(result), made.made)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// reviewOf is review_read's answer.
type reviewOf struct {
	Review  api.Review `json:"review"`
	CIError string     `json:"ci_error"`
}

func TestBranchReadOutsideARepositorySaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Git = seams.Git{}
	session := serve(t, deps)

	// Act
	result := call(t, session, "branch_read", map[string]any{})

	// Assert
	if !strings.Contains(failure(result), "not running in a git repository") {
		t.Errorf("branch_read outside a repository failed %q, want it to say so", failure(result))
	}
}

func TestReviewReadWithNoForgeFindsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge = seams.Forge{}
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	if answer := structured[reviewOf](t, result); answer.Review.Found || failure(result) != "" {
		t.Errorf("review_read with no forge = %+v (failure %q), want none found", answer, failure(result))
	}
}

func TestReviewReadOutsideARepositoryFindsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Git = seams.Git{}
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	if answer := structured[reviewOf](t, result); answer.Review.Found || failure(result) != "" {
		t.Errorf("review_read outside a repository = %+v (failure %q), want none found", answer, failure(result))
	}
}

func TestReviewReadOfAMergedPullRequestReadsNoCI(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
		return forge.PullRequest{Number: 42, State: forge.StateMerged}, true, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	if answer := structured[reviewOf](t, result); !answer.Review.Found || answer.Review.Ci != nil {
		t.Errorf("review_read of a merged pull request = %+v (failure %q), want it with no CI", answer, failure(result))
	}
}

func TestReviewReadWithNoPullRequestFindsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
		return forge.PullRequest{}, false, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	if answer := structured[reviewOf](t, result); answer.Review.Found || answer.Review.Pull != nil {
		t.Errorf("review_read with no pull request = %+v (failure %q), want none", answer, failure(result))
	}
}

func TestReviewReadWithNoCIToReadCarriesNone(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge.CheckStatus = nil
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	if answer := structured[reviewOf](t, result); !answer.Review.Found || answer.Review.Ci != nil {
		t.Errorf("review_read with no CI to read = %+v (failure %q), want #42 alone", answer, failure(result))
	}
}

func TestReviewReadWhoseCICannotBeReadSaysWhyBesideThePullRequest(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
		return forge.CI{}, errTracker
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	answer := structured[reviewOf](t, result)
	if answer.Review.Pull == nil || answer.Review.Ci != nil || answer.CIError == "" ||
		strings.Contains(answer.CIError, "jira.internal.example") {
		t.Errorf("review_read = %+v (failure %q), want #42 with why its CI was not read", answer, failure(result))
	}
}

func TestReviewReadThatCannotReadTheBranchOrItsPullRequestFails(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*mcpserver.Deps){
		"branch": func(deps *mcpserver.Deps) {
			deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errTracker }
		},
		"pull request": func(deps *mcpserver.Deps) {
			deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{}, false, errTracker
			}
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := reviewDeps(&[]string{})
			arrange(&deps)
			session := serve(t, deps)

			// Act
			result := call(t, session, "review_read", map[string]any{})

			// Assert
			if failure(result) == "" {
				t.Errorf("review_read whose %s read failed answered %+v, want it to fail", name, result.StructuredContent)
			}
		})
	}
}

func TestBranchReadThatFailsFails(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errTracker }
	session := serve(t, deps)

	// Act
	result := call(t, session, "branch_read", map[string]any{})

	// Assert
	if failure(result) == "" {
		t.Error("branch_read whose read failed answered, want it to fail")
	}
}

func TestCheckLogOfACheckWithNoLogIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*mcpserver.Deps){
		"no log read": func(deps *mcpserver.Deps) { deps.Forge.JobLog = nil },
		"a status": func(deps *mcpserver.Deps) {
			deps.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
				status := failedCheck()
				status.LogAvailable = false

				return forge.CI{Checks: []forge.Check{status}}, nil
			}
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := reviewDeps(&[]string{})
			arrange(&deps)
			session := serve(t, deps)

			// Act
			result := call(t, session, "check_log", map[string]any{"id": checkID})

			// Assert
			if !strings.Contains(failure(result), "the forge keeps no log for this check") {
				t.Errorf("check_log with %s failed %q, want no log to read", name, failure(result))
			}
		})
	}
}

func TestCheckLogThatCannotBeReadFails(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*mcpserver.Deps){
		"the log": func(deps *mcpserver.Deps) {
			deps.Forge.JobLog = func(context.Context, forge.Check) (forge.JobLog, error) { return forge.JobLog{}, errTracker }
		},
		"the CI": func(deps *mcpserver.Deps) {
			deps.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
				return forge.CI{}, errTracker
			}
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := reviewDeps(&[]string{})
			arrange(&deps)
			session := serve(t, deps)

			// Act
			result := call(t, session, "check_log", map[string]any{"id": checkID})

			// Assert
			if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
				t.Errorf("check_log whose %s read failed: %q, want a failure naming no host", name, told)
			}
		})
	}
}

func TestReviewQueueWithNoForgeIsUnavailable(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge = seams.Forge{}
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_queue", map[string]any{})

	// Assert
	answer := structured[struct {
		Queue api.ReviewQueue `json:"queue"`
	}](t, result)

	if answer.Queue.Available || answer.Queue.Requests == nil {
		t.Errorf("review_queue with no forge = %+v (failure %q), want it unavailable", answer.Queue, failure(result))
	}
}

func TestReviewQueueThatCannotBeReadFails(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := reviewDeps(&[]string{})
	deps.Forge.ReviewRequests = func(context.Context) (forge.ReviewQueue, error) { return forge.ReviewQueue{}, errTracker }
	session := serve(t, deps)

	// Act
	result := call(t, session, "review_queue", map[string]any{})

	// Assert
	if failure(result) == "" {
		t.Error("review_queue whose read failed answered, want it to fail")
	}
}

// noForgeErrors are a review read that found no forge to ask: no remote, or
// one on a host that is no forge workflow can read.
func noForgeErrors() map[string]error {
	return map[string]error{
		"no remote":     fmt.Errorf("reading the remote: %w", forge.ErrNotARemote),
		"unknown forge": fmt.Errorf("git.example.com: %w", forge.ErrUnknownForge),
	}
}

func TestReviewQueueWhereTheRemoteIsNoForgeIsUnavailable(t *testing.T) {
	t.Parallel()

	for name, noForge := range noForgeErrors() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := reviewDeps(&[]string{})
			deps.Forge.ReviewRequests = func(context.Context) (forge.ReviewQueue, error) {
				return forge.ReviewQueue{}, noForge
			}
			session := serve(t, deps)

			// Act
			result := call(t, session, "review_queue", map[string]any{})

			// Assert
			answer := structured[struct {
				Queue api.ReviewQueue `json:"queue"`
			}](t, result)

			if failure(result) != "" || answer.Queue.Available {
				t.Errorf("review_queue = %+v (failure %q), want it unavailable, as the web answers",
					answer.Queue, failure(result))
			}
		})
	}
}

func TestReviewReadWhereTheRemoteIsNoForgeFindsNone(t *testing.T) {
	t.Parallel()

	for name, noForge := range noForgeErrors() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := reviewDeps(&[]string{})
			deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{}, false, noForge
			}
			session := serve(t, deps)

			// Act
			result := call(t, session, "review_read", map[string]any{})

			// Assert
			answer := structured[reviewOf](t, result)

			if failure(result) != "" || answer.Review.Found || answer.Review.Announced != api.ReviewAnnouncedNone {
				t.Errorf("review_read = %+v (failure %q), want none found, none announced",
					answer.Review, failure(result))
			}
		})
	}
}

func TestReviewReadOfAPullFoundWithNoStoreCannotSayWhetherItWasAnnounced(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, reviewDeps(&[]string{}))

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	if answer := structured[reviewOf](t, result); answer.Review.Announced != api.ReviewAnnouncedUnknown {
		t.Errorf("review_read's announced = %q (failure %q), want unknown: there is no store to read",
			answer.Review.Announced, failure(result))
	}
}

func TestReviewReadMarksTheAddressesOthersChoseUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, reviewDeps(&[]string{}))

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	answer := structured[struct {
		Untrusted []string `json:"untrusted"`
	}](t, result)

	for _, field := range []string{"review.pull.title", "review.pull.url", "review.ci.checks[].url"} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

func TestReviewQueueMarksWhatOthersWroteUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, reviewDeps(&[]string{}))

	// Act
	result := call(t, session, "review_queue", map[string]any{})

	// Assert
	answer := structured[struct {
		Untrusted []string `json:"untrusted"`
	}](t, result)

	for _, field := range []string{
		"queue.requests[].title", "queue.requests[].author", "queue.requests[].repository", "queue.requests[].url",
		"queue.requests[].facets[].label", "queue.requests[].facets[].value",
		"queue.facet_order[].label", "queue.facet_order[].value",
	} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

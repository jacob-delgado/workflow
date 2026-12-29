// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// toolOpen is the tool that opens a pull request.
const toolOpen = "pull_request_open"

// errNoSuchLabel is a label the forge would not add to a pull request it
// opened.
var errNoSuchLabel = errors.New("no such label")

func TestPullRequestOpenWithNowhereToOpenItIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*mcpserver.Deps){
		"no repository": func(deps *mcpserver.Deps) { deps.Git = seams.Git{} },
		"no forge":      func(deps *mcpserver.Deps) { deps.Forge.CreatePullRequest = nil },
		"no commits": func(deps *mcpserver.Deps) {
			deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) {
				return gitrepo.Branch{Name: startedBranch, Base: originMain}, nil
			}
		},
		"the base itself, ahead of the remote's": func(deps *mcpserver.Deps) {
			deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) {
				return gitrepo.Branch{
					Name: "main", Head: "b2", Base: originMain, BaseRemote: originRemote, PushRemote: originRemote,
					Upstream: originMain, Ahead: 1, Commits: []gitrepo.Commit{{Hash: "b2", Subject: "fix: straight onto main"}},
				}, nil
			}
		},
		"one open already": func(deps *mcpserver.Deps) {
			deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
				return forge.PullRequest{Number: 41, State: forge.StateOpen}, true, nil
			}
		},
		"a push that failed": func(deps *mcpserver.Deps) {
			deps.Git.Push = func(context.Context, string) (proc.Output, error) {
				lines := make(chan string, 1)
				lines <- "rejected"

				close(lines)

				return proc.Output{Lines: lines, Wait: func() error { return errWrite }, Stop: func() {}}, nil
			}
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			deps := openingDeps(made)
			arrange(&deps)
			session := serve(t, deps)

			// Act
			result := call(t, session, toolOpen, map[string]any{})

			// Assert
			if !strings.HasPrefix(failure(result), "refused: ") || slices.ContainsFunc(made.made, opensOrPushesTheBase) {
				t.Errorf("pull_request_open with %s: %q, made %v; want it refused unopened", name, failure(result), made.made)
			}
		})
	}
}

// opensOrPushesTheBase reports a write that opened a pull request, or that
// pushed the base itself, which no refusal makes.
func opensOrPushesTheBase(made string) bool {
	return strings.HasPrefix(made, "open ") || made == "push main"
}

func TestPullRequestOpenTheForgeRefusesFails(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := openingDeps(&writes{})
	deps.Forge.CreatePullRequest = func(context.Context, forge.NewPullRequest) (forge.Created, error) {
		return forge.Created{}, errWrite
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
		t.Errorf("pull_request_open the forge refused: %q, want a failure naming no host", told)
	}
}

func TestPullRequestOpenWhoseBranchCannotBeReadFails(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := openingDeps(&writes{})
	deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errWrite }
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	if failure(result) == "" {
		t.Error("pull_request_open whose branch could not be read answered, want it to fail")
	}
}

func TestPullRequestOpenWhosePushCannotStartFails(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := openingDeps(made)
	deps.Git.Push = func(context.Context, string) (proc.Output, error) { return proc.Output{}, errWrite }
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	if failure(result) == "" || slices.ContainsFunc(made.made, opensOrPushesTheBase) {
		t.Errorf("pull_request_open whose push did not start: %q, made %v; want it to fail unopened",
			failure(result), made.made)
	}
}

func TestPullRequestOpenOfAPushedBranchPushesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := openingDeps(made)
	deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) {
		return gitrepo.Branch{
			Name: startedBranch, Head: "b2", Base: originMain, Upstream: "origin/feat/PROJ-7-redact-tokens",
			PushRemote: originRemote, Commits: []gitrepo.Commit{{Hash: "b2", Subject: "feat: redact tokens"}},
		}, nil
	}
	deps.DryRun = true
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	if said := structured[opened](t, result).Said; strings.Contains(said, "push") || !strings.Contains(said, "open") {
		t.Errorf("pull_request_open of a pushed branch says %q (failure %q), want an open with no push",
			said, failure(result))
	}
}

func TestPullRequestOpenWhoseFollowUpsFailIsStillOpen(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := openingDeps(&writes{})
	deps.Jira.LinkPullRequest = func(context.Context, jira.Key, string, string) error { return errWrite }
	deps.Jira.Transition = func(context.Context, jira.Key, jira.Transition, []jira.FieldValue) error { return errWrite }
	deps.Forge.CreatePullRequest = func(context.Context, forge.NewPullRequest) (forge.Created, error) {
		return forge.Created{Pull: forge.PullRequest{Number: 42, URL: pullURL}, Shortfall: errNoSuchLabel}, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	answer := structured[opened](t, result)
	if !answer.Done || answer.Opened == nil || len(answer.Opened.FollowUps) != 2 ||
		answer.Opened.FollowUps[0].Done || answer.Opened.FollowUps[1].Done {
		t.Errorf("pull_request_open = %+v (failure %q), want it open, neither follow-up done", answer, failure(result))
	}
}

func TestPullRequestOpenWithNoReviewStatusOnlyLinksIt(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := openingDeps(&writes{})
	deps.Config.Jira.ReviewStatus = ""
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	answer := structured[opened](t, result)
	if answer.Opened == nil || len(answer.Opened.FollowUps) != 1 || answer.Opened.FollowUps[0].Action != "link" {
		t.Errorf("pull_request_open with no review status = %+v (failure %q), want the link alone",
			answer, failure(result))
	}
}

func TestPullRequestOpenOfABranchNamingNoIssueFollowsNothingUp(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := openingDeps(made)
	deps.Jira.LinkPullRequest = nil
	deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) {
		return gitrepo.Branch{
			Name: "tidy", Head: "b2", Base: originMain, PushRemote: originRemote,
			Commits: []gitrepo.Commit{{Hash: "b2", Subject: "chore: tidy"}},
		}, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	answer := structured[opened](t, result)
	if answer.Opened == nil || answer.Opened.FollowUps == nil || len(answer.Opened.FollowUps) != 0 {
		t.Errorf("pull_request_open of tidy = %+v (failure %q), want no follow-ups", answer, failure(result))
	}
}

func TestPullRequestOpenWithNoLinkToMakeOnlyMovesTheIssue(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := openingDeps(made)
	deps.Jira.LinkPullRequest = nil
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	answer := structured[opened](t, result)
	if answer.Opened == nil || len(answer.Opened.FollowUps) != 1 || answer.Opened.FollowUps[0].Action != "transition" {
		t.Errorf("pull_request_open with no link = %+v (failure %q), want the move alone", answer, failure(result))
	}
}

func TestPullRequestOpenQuotesARejectedPushUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := openingDeps(&writes{})
	deps.Git.Push = func(context.Context, string) (proc.Output, error) {
		lines := make(chan string, 1)
		lines <- "remote: rejected, read the policy"

		close(lines)

		return proc.Output{Lines: lines, Wait: func() error { return errWrite }, Stop: func() {}}, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolOpen, map[string]any{})

	// Assert
	if _, quoted, marked := strings.Cut(failure(result), "untrusted"); !marked ||
		!strings.Contains(quoted, "remote: rejected") {
		t.Errorf("pull_request_open whose push was rejected: %q, want git's words quoted untrusted", failure(result))
	}
}

func TestPullRequestOpenSaysItReplacesWhatWasThere(t *testing.T) {
	t.Parallel()

	// Act
	offered := toolNames(t, serve(t, openingDeps(&writes{})))

	// Assert
	if hints := offered[toolOpen]; hints == nil || hints.DestructiveHint == nil || !*hints.DestructiveHint {
		t.Errorf("%s's hints = %+v, want destructive: it moves the issue on", toolOpen, hints)
	}
}

func TestPullRequestOpenStillReadingWhenStdinClosesStillOpens(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	began, release := make(chan struct{}), make(chan struct{})
	deps := openingDeps(made)
	branch := deps.Git.Branch
	deps.Git.Branch = func(ctx context.Context) (gitrepo.Branch, error) {
		close(began)

		select {
		case <-release:
			return branch(ctx)
		case <-ctx.Done():
			return gitrepo.Branch{}, ctx.Err()
		}
	}
	session := serve(t, deps)

	go func() {
		_, _ = session.client.CallTool(t.Context(), &mcp.CallToolParams{Name: toolOpen})
	}()

	waitFor(t, began, "the open to read the branch")

	// Act: the client's input ends while the open is still reading
	_ = session.toServer.Close()

	// Assert: the server is still waiting on the open
	select {
	case err := <-session.ended:
		t.Fatalf("Serve returned %v with an open still reading, want it to wait for the open", err)
	case <-time.After(200 * time.Millisecond):
	}

	// Act: the branch is read
	close(release)

	// Assert: the pull request was still opened, and Serve then returned
	select {
	case err := <-session.ended:
		if err != nil {
			t.Errorf("Serve = %v once the open landed, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve went on once the open landed, want it to return")
	}

	if !slices.ContainsFunc(made.made, opensOrPushesTheBase) {
		t.Errorf("made %v, want the pull request opened though the input ended as the branch was read", made.made)
	}
}

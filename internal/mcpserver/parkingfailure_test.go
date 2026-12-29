// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/store"
)

// errParkingSeam is a seam under a parking tool failing.
var errParkingSeam = errors.New("the seam failed")

// noForge is what a merge with no forge set up for it is told.
const noForge = "no forge is set up"

// unanswered is what a tool says of a failure in none of the classes it
// tells apart, whose own words stay off the answer.
const unanswered = "could not be completed"

// foundPull is a FindPullRequest that finds pull, found as found.
func foundPull(pull forge.PullRequest, found bool) func(context.Context, string) (forge.PullRequest, bool, error) {
	return func(context.Context, string) (forge.PullRequest, bool, error) { return pull, found, nil }
}

// parkingRefusal is a parking tool asked with args over deps changed by
// change, and what its failure says.
type parkingRefusal struct {
	tool   string
	args   map[string]any
	change func(*mcpserver.Deps)
	says   string
}

func TestAParkingToolThatCannotParkSaysWhyAndParksNothing(t *testing.T) {
	t.Parallel()

	squash := map[string]any{methodArg: string(forge.MergeSquash)}

	cases := map[string]parkingRefusal{
		"an announcement with no messaging": {
			tool: toolAnnounce, args: map[string]any{}, says: "no messaging is set up",
			change: func(deps *mcpserver.Deps) { deps.Config.Messaging = config.Messaging{} },
		},
		"an announcement of no pull request": {
			tool: toolAnnounce, args: map[string]any{}, says: "no pull request to announce",
			change: func(deps *mcpserver.Deps) { deps.Forge.FindPullRequest = foundPull(forge.PullRequest{}, false) },
		},
		"an announcement of a pull request merging": {
			tool: toolAnnounce, args: map[string]any{}, says: "merging",
			change: func(deps *mcpserver.Deps) {
				deps.Forge.FindPullRequest = foundPull(forge.PullRequest{Number: 42, State: forge.StateMerging}, true)
			},
		},
		"an announcement whose pull request cannot be found": {
			tool: toolAnnounce, args: map[string]any{}, says: unanswered,
			change: func(deps *mcpserver.Deps) {
				deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
					return forge.PullRequest{}, false, errParkingSeam
				}
			},
		},
		"a Summary with no messaging": {
			tool: toolSummaryPost, args: map[string]any{textArg: summaryMarkdown}, says: "no messaging is set up",
			change: func(deps *mcpserver.Deps) { deps.Config.Messaging = config.Messaging{} },
		},
		"a blank Summary": {
			tool: toolSummaryPost, args: map[string]any{textArg: "  "}, says: "blank",
			change: func(*mcpserver.Deps) {},
		},
		"a merge outside a repository": {
			tool: toolMerge, args: squash, says: "not running in a git repository",
			change: func(deps *mcpserver.Deps) { deps.Git.Branch = nil },
		},
		"a merge with no pull request find": {
			tool: toolMerge, args: squash, says: noForge,
			change: func(deps *mcpserver.Deps) { deps.Forge.FindPullRequest = nil },
		},
		"a merge with no CI read": {
			tool: toolMerge, args: squash, says: noForge,
			change: func(deps *mcpserver.Deps) { deps.Forge.CheckStatus = nil },
		},
		"a merge with no merge methods": {
			tool: toolMerge, args: squash, says: noForge,
			change: func(deps *mcpserver.Deps) { deps.Forge.MergeMethods = nil },
		},
		"a merge whose branch cannot be read": {
			tool: toolMerge, args: squash, says: unanswered,
			change: func(deps *mcpserver.Deps) {
				deps.Git.Branch = func(context.Context) (gitrepo.Branch, error) { return gitrepo.Branch{}, errParkingSeam }
			},
		},
		"a merge whose pull request cannot be found": {
			tool: toolMerge, args: squash, says: unanswered,
			change: func(deps *mcpserver.Deps) {
				deps.Forge.FindPullRequest = func(context.Context, string) (forge.PullRequest, bool, error) {
					return forge.PullRequest{}, false, errParkingSeam
				}
			},
		},
		"a merge of no pull request": {
			tool: toolMerge, args: squash, says: "no open pull request",
			change: func(deps *mcpserver.Deps) { deps.Forge.FindPullRequest = foundPull(forge.PullRequest{}, false) },
		},
		"a merge of a pull request closed": {
			tool: toolMerge, args: squash, says: "no open pull request",
			change: func(deps *mcpserver.Deps) {
				deps.Forge.FindPullRequest = foundPull(forge.PullRequest{Number: 42, State: forge.StateClosed}, true)
			},
		},
		"a Summary with no store reached": {
			tool: toolSummaryPost, args: map[string]any{textArg: summaryMarkdown}, says: "only the person",
			change: func(deps *mcpserver.Deps) { deps.Parking.Park = nil },
		},
		"a merge whose methods cannot be read": {
			tool: toolMerge, args: squash, says: unanswered,
			change: func(deps *mcpserver.Deps) {
				deps.Forge.MergeMethods = func(context.Context) ([]forge.MergeMethod, error) { return nil, errParkingSeam }
			},
		},
		"a merge whose CI cannot be read": {
			tool: toolMerge, args: squash, says: unanswered,
			change: func(deps *mcpserver.Deps) {
				deps.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
					return forge.CI{}, errParkingSeam
				}
			},
		},
		"a Summary the store cannot park": {
			tool: toolSummaryPost, args: map[string]any{textArg: summaryMarkdown}, says: unanswered,
			change: func(deps *mcpserver.Deps) {
				deps.Parking.Park = func(context.Context, store.PendingWrite) (store.PendingWrite, error) {
					return store.PendingWrite{}, errParkingSeam
				}
			},
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := store.New(t.TempDir(), store.ModeWrites)
			deps := parkingDeps(kept, &[]forge.PullRequest{})
			tt.change(&deps)
			session := serve(t, deps)

			// Act
			result := call(t, session, tt.tool, tt.args)

			// Assert
			if !strings.Contains(failure(result), tt.says) || len(waitingIn(t, kept)) != 0 {
				t.Errorf("%s failed with %q; want it to say %q and nothing parked", tt.tool, failure(result), tt.says)
			}
		})
	}
}

func TestTheAnnouncementOfAMergedPullRequestIsParkedAsMerged(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	deps := parkingDeps(kept, &[]forge.PullRequest{})
	deps.Forge.FindPullRequest = foundPull(forge.PullRequest{
		Number: 42, URL: "https://github.com/example/repo/pull/42", Title: "Redact the tokens",
		State: forge.StateMerged, HeadCommit: parkedHead,
	}, true)
	session := serve(t, deps)

	// Act
	result := call(t, session, toolAnnounce, map[string]any{})

	// Assert
	if waiting := waitingIn(t, kept); len(waiting) != 1 || waiting[0].Moment != "merged" {
		t.Errorf("%s parked %+v (failure %q), want the announcement parked as merged", toolAnnounce, waiting,
			failure(result))
	}
}

func TestApprovalStatusSaysWhyAParkedWriteCouldNotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &[]forge.PullRequest{})
	deps.Parking.Parked = func(context.Context, string) (store.PendingWrite, bool, error) {
		return store.PendingWrite{}, false, errParkingSeam
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": "K7QF2M9XWA"})

	// Assert
	if !strings.Contains(failure(result), unanswered) {
		t.Errorf("%s failed with %q, want the read's failure said", toolApprovalStatus, failure(result))
	}
}

func TestApprovalStatusWithNoStoreReachedIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &[]forge.PullRequest{})
	deps.Parking.Parked = nil
	session := serve(t, deps)

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": "K7QF2M9XWA"})

	// Assert
	if !strings.Contains(failure(result), "only the person") {
		t.Errorf("%s with no store failed with %q, want it refused", toolApprovalStatus, failure(result))
	}
}

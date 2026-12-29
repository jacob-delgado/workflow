// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// checkID is the failed check whose log the forge keeps.
const checkID = "7"

// failedCheck is check 7, which failed with a log to read.
func failedCheck() forge.Check {
	return forge.Check{ID: checkID, Name: "test", State: forge.CIFailed, LogAvailable: true, Reason: "exit 1"}
}

// workingGit is a feature branch, one commit ahead of its upstream.
func workingGit() seams.Git {
	return seams.Git{Branch: func(context.Context) (gitrepo.Branch, error) {
		return gitrepo.Branch{
			Name: "feat/PROJ-7-redact", Head: "b2", Base: originMain, BaseRemote: originRemote, Ahead: 1,
			Commits: []gitrepo.Commit{{Hash: "b2", Subject: "feat: redact" + tagged}},
		}, nil
	}}
}

// reviewingForge has the branch's open pull request, whose CI has check 7
// failed, with the log readLog records reading; and one review waiting.
func reviewingForge(readLog *[]string) seams.Forge {
	return seams.Forge{
		FindPullRequest: func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{Number: 42, Title: "Redact tokens", State: forge.StateOpen}, true, nil
		},
		CheckStatus: func(context.Context, forge.PullRequest, string) (forge.CI, error) {
			return forge.CI{State: forge.CIFailed, Total: 1, Done: 1, Failed: 1, Checks: []forge.Check{failedCheck()}}, nil
		},
		JobLog: func(_ context.Context, check forge.Check) (forge.JobLog, error) {
			*readLog = append(*readLog, check.ID)

			return forge.JobLog{Text: "FAIL redact_test.go:12" + tagged, Truncated: true}, nil
		},
		ReviewRequests: func(context.Context) (forge.ReviewQueue, error) {
			return forge.ReviewQueue{Requests: []forge.ReviewRequest{
				{Number: 9, Title: "Later", OpenedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)},
				{Number: 8, Title: "Sooner", OpenedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)},
			}}, nil
		},
	}
}

// reviewDeps are readDeps over workingGit and reviewingForge.
func reviewDeps(readLog *[]string) mcpserver.Deps {
	deps := readDeps(trackerSeams())
	deps.Git, deps.Forge = workingGit(), reviewingForge(readLog)

	return deps
}

func TestBranchReadAnswersTheBranchInTheReportShape(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, reviewDeps(&[]string{}))

	// Act
	result := call(t, session, "branch_read", map[string]any{})

	// Assert
	answer := structured[struct {
		Branch api.Branch `json:"branch"`
	}](t, result)

	if answer.Branch.Name != "feat/PROJ-7-redact" || len(answer.Branch.Commits) != 1 ||
		!answer.Branch.Commits[0].Unpushed || strings.ContainsRune(answer.Branch.Commits[0].Subject, '\U000E0064') {
		t.Errorf("branch_read = %+v (failure %q), want the branch, its commit unpushed and seen", answer.Branch,
			failure(result))
	}
}

func TestReviewReadAnswersThePullRequestAndItsCI(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, reviewDeps(&[]string{}))

	// Act
	result := call(t, session, "review_read", map[string]any{})

	// Assert
	answer := structured[struct {
		Review api.Review `json:"review"`
	}](t, result)

	if !answer.Review.Found || answer.Review.Pull == nil || answer.Review.Pull.Number != 42 ||
		answer.Review.Ci == nil || len(answer.Review.Ci.Checks) != 1 {
		t.Errorf("review_read = %+v (failure %q), want #42 with its failed check", answer.Review, failure(result))
	}
}

func TestCheckLogReadsTheEndOfAFailedChecksLog(t *testing.T) {
	t.Parallel()

	// Arrange
	var readLog []string

	session := serve(t, reviewDeps(&readLog))

	// Act
	result := call(t, session, "check_log", map[string]any{"id": checkID})

	// Assert
	answer := structured[struct {
		Log api.JobLog `json:"log"`
	}](t, result)

	if !strings.HasPrefix(answer.Log.Text, "FAIL redact_test.go:12") || !answer.Log.Truncated ||
		strings.ContainsRune(answer.Log.Text, '\U000E0064') {
		t.Errorf("check_log = %+v (failure %q), want the log's end, seen", answer.Log, failure(result))
	}
}

func TestCheckLogReadsNoCheckTheCurrentPullRequestDoesNotList(t *testing.T) {
	t.Parallel()

	// Arrange
	var readLog []string

	session := serve(t, reviewDeps(&readLog))

	// Act
	result := call(t, session, "check_log", map[string]any{"id": "99"})

	// Assert
	if !strings.Contains(failure(result), "no check of the current pull request has that id") || len(readLog) != 0 {
		t.Errorf("check_log of 99 failed %q, read %v; want it refused, reading no log", failure(result), readLog)
	}
}

func TestReviewQueueListsTheLongestWaitingFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, reviewDeps(&[]string{}))

	// Act
	result := call(t, session, "review_queue", map[string]any{})

	// Assert
	answer := structured[struct {
		Queue api.ReviewQueue `json:"queue"`
	}](t, result)

	if !answer.Queue.Available || len(answer.Queue.Requests) != 2 || answer.Queue.Requests[0].Number != 8 {
		t.Errorf("review_queue = %+v (failure %q), want #8, then #9", answer.Queue, failure(result))
	}
}

// errStoreUnread is a store that could not be read.
var errStoreUnread = errors.New("the store could not be read")

func TestReviewReadSaysWhetherThePullRequestWasAnnounced(t *testing.T) {
	t.Parallel()

	ready := loop.Announced{Pull: 42, Moment: messaging.MomentReady}
	for name, test := range map[string]struct {
		records []loop.AnnounceRecord
		err     error
		want    api.ReviewAnnounced
	}{
		"posted": {
			records: []loop.AnnounceRecord{{Made: ready, Generation: 1, Posted: true}}, want: api.ReviewAnnouncedPosted,
		},
		"unconfirmed": {
			records: []loop.AnnounceRecord{{Made: ready, Generation: 1}}, want: api.ReviewAnnouncedUnconfirmed,
		},
		"none":   {records: nil, want: api.ReviewAnnouncedNone},
		"unread": {err: errStoreUnread, want: api.ReviewAnnouncedUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := reviewDeps(&[]string{})
			deps.Announced = func(context.Context) ([]loop.AnnounceRecord, error) { return test.records, test.err }
			session := serve(t, deps)

			// Act
			result := call(t, session, "review_read", map[string]any{})

			// Assert
			answer := structured[struct {
				Review api.Review `json:"review"`
			}](t, result)
			if answer.Review.Announced != test.want {
				t.Errorf("review_read's announced = %q (failure %q), want %q", answer.Review.Announced,
					failure(result), test.want)
			}
		})
	}
}

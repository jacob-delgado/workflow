// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// hookVia is how parkingDeps' messaging posts: to Slack, by its webhook.
const hookVia = "Slack, by incoming webhook"

// parkedWithoutAsking parks write in kept as another surface would, at
// parkedAt, in repo.
func parkedWithoutAsking(t *testing.T, kept store.Store, repo string, parkedAt time.Time) store.PendingWrite {
	t.Helper()

	parked, err := kept.Park(t.Context(), store.PendingWrite{
		ParkedAt: parkedAt, Repo: repo, Surface: "web", Actor: "agent session other",
		Write: tier.PostActivity, Channel: "#releases", Text: summaryMarkdown, Via: hookVia,
	})
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	return parked
}

func TestApprovalStatusOfAWriteLeftPastItsHourIsExpired(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	stale := parkedWithoutAsking(t, kept, parkedRepo, time.Now().Add(-2*store.ApprovalLife))
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": stale.ID})

	// Assert
	answer := structured[struct {
		Decision string `json:"decision"`
	}](t, result)
	if answer.Decision != "expired" {
		t.Errorf("%s = %+v (failure %q), want the write read as expired", toolApprovalStatus, answer, failure(result))
	}
}

func TestApprovalStatusOfAWriteInAnotherRepositoryIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	elsewhere := parkedWithoutAsking(t, kept, "github.com/example/other", time.Now())
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": elsewhere.ID})

	// Assert
	if !strings.Contains(failure(result), "no write waits") {
		t.Errorf("%s of another repository's write failed with %q, want it refused as none here",
			toolApprovalStatus, failure(result))
	}
}

func TestAPostIsParkedWithTheWayMessagingPostsNow(t *testing.T) {
	t.Parallel()

	for tool, args := range map[string]map[string]any{
		toolAnnounce: {}, toolSummaryPost: {textArg: summaryMarkdown},
	} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := store.New(t.TempDir(), store.ModeWrites)
			session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

			// Act
			result := call(t, session, tool, args)

			// Assert
			waiting := waitingIn(t, kept)
			if len(waiting) != 1 || waiting[0].Via != hookVia {
				t.Errorf("%s parked %+v (failure %q), want it parked to go %s", tool, waiting, failure(result), hookVia)
			}
		})
	}
}

func TestAMergeIsParkedWithNoWayToPost(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	call(t, session, toolMerge, map[string]any{methodArg: string(forge.MergeSquash)})

	// Assert
	if waiting := waitingIn(t, kept); len(waiting) != 1 || waiting[0].Via != "" {
		t.Errorf("%s parked %+v, want the merge parked with no way to post", toolMerge, waiting)
	}
}

func TestASummaryTooLongIsRefusedBeforeItParks(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	deps := parkingDeps(kept, &[]forge.PullRequest{})
	deps.Config.Messaging = config.Messaging{
		Kind: config.KindDiscord, WebhookURL: "https://discord.example/api/webhooks/1/x",
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolSummaryPost, map[string]any{textArg: strings.Repeat("x", 2500)})

	// Assert
	if !strings.Contains(failure(result), "too long for Discord") || len(waitingIn(t, kept)) != 0 {
		t.Errorf("%s of 2500 characters failed with %q; want it refused as too long, nothing parked",
			toolSummaryPost, failure(result))
	}
}

func TestApprovalStatusOfAnApprovedWriteSaysTheRunIsNotRecorded(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parked := parkedWithoutAsking(t, kept, parkedRepo, time.Now())

	_, err := kept.Decide(t.Context(), store.Approval{
		ID: parked.ID, Digest: parked.Digest(), Decision: store.Approved, At: time.Now(),
	})
	if err != nil {
		t.Fatalf("approving: %v", err)
	}

	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": parked.ID})

	// Assert
	answer := structured[struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}](t, result)
	if answer.Decision != "approved" || !strings.Contains(answer.Note, "review_read") {
		t.Errorf("%s = %+v (failure %q), want approved with a note naming review_read to confirm the run",
			toolApprovalStatus, answer, failure(result))
	}
}

func TestApprovalStatusOfAWaitingWriteCarriesNoNote(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parked := parkedWithoutAsking(t, kept, parkedRepo, time.Now())
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": parked.ID})

	// Assert
	answer := structured[struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}](t, result)
	if answer.Decision != "waiting" || answer.Note != "" {
		t.Errorf("%s = %+v (failure %q), want waiting with no note", toolApprovalStatus, answer, failure(result))
	}
}

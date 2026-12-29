// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package approval_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
)

// errForge is the forge failing whatever it is asked.
var errForge = errors.New("the forge failed")

// approvedWith parks write here and approves it as shown, through runners
// world's runners changed by change.
func approvedWith(
	t *testing.T, write store.PendingWrite, world *world, change func(*approval.Runners),
) (approval.Approved, error) {
	t.Helper()

	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	parked := park(t, parking, write)
	runners := world.runners()
	change(&runners)

	return approval.Approve(t.Context(), parking, runners, approval.Shown{ID: parked.ID, Digest: parked.Digest()})
}

func TestNoDecisionIsMadeWhereTheStoreIsNotReached(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	_, approved := approval.Approve(t.Context(), seams.Parking{}, world.runners(), approval.Shown{ID: "x", Digest: ""})
	_, rejected := approval.Reject(t.Context(), seams.Parking{}, "x")

	// Assert
	if !errors.Is(approved, approval.ErrParkingUnavailable) || !errors.Is(rejected, approval.ErrParkingUnavailable) {
		t.Errorf("Approve = %v, Reject = %v; want approval.ErrParkingUnavailable", approved, rejected)
	}
}

func TestAParkedWriteThatCannotBeReadIsNotDecided(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	parking.Parked = func(context.Context, string) (store.PendingWrite, bool, error) {
		return store.PendingWrite{}, false, errForge
	}

	// Act
	_, err := approval.Reject(t.Context(), parking, "x")

	// Assert
	if !errors.Is(err, errForge) {
		t.Errorf("Reject = %v, want the read's failure", err)
	}
}

func TestARejectionTooLateIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parking := parkingIn(kept, here)
	parked := park(t, parking, readyAnnouncement())
	parking.Decide = func(ctx context.Context, decided store.Approval) (store.PendingWrite, error) {
		decided.At = parkedAt().Add(store.ApprovalLife)

		return kept.Decide(ctx, decided)
	}

	// Act
	_, err := approval.Reject(t.Context(), parking, parked.ID)

	// Assert
	if !errors.Is(err, store.ErrApprovalExpired) {
		t.Errorf("Reject = %v, want store.ErrApprovalExpired", err)
	}
}

func TestAnAnnouncementWhoseCheckFailedIsNotPosted(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	_, err := approvedWith(t, readyAnnouncement(), world, func(runners *approval.Runners) {
		runners.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
			return forge.CI{State: forge.CIFailed}, nil
		}
	})

	// Assert
	if !errors.Is(err, loop.ErrCIFailed) || len(world.posts) != 0 {
		t.Errorf("Approve = %v, posted %q; want loop.ErrCIFailed and nothing posted", err, world.posts)
	}
}

func TestAMergedAnnouncementIsPostedAsMerged(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}
	merged := readyAnnouncement()
	merged.Moment = approval.MomentName(messaging.MomentMerged)

	// Act
	_, err := approvedWith(t, merged, world, func(*approval.Runners) {})

	// Assert
	if err != nil || merged.Moment != "merged" || len(world.posts) != 1 {
		t.Errorf("Approve = %v, moment %q, posted %q; want the merged announcement posted once",
			err, merged.Moment, world.posts)
	}
}

func TestAnAnnouncementOfNoMomentIsNotPosted(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}
	tampered := readyAnnouncement()
	tampered.Moment = "whenever"

	// Act
	_, err := approvedWith(t, tampered, world, func(*approval.Runners) {})

	// Assert
	if !errors.Is(err, approval.ErrNotParkable) || len(world.posts) != 0 {
		t.Errorf("Approve = %v, posted %q; want approval.ErrNotParkable and nothing posted", err, world.posts)
	}
}

func TestAPullRequestThatCannotBeReadIsNotRun(t *testing.T) {
	t.Parallel()

	for name, write := range map[string]store.PendingWrite{"announcement": readyAnnouncement(), "merge": squashMerge()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := &world{head: shownHead}

			// Act
			_, err := approvedWith(t, write, world, func(runners *approval.Runners) {
				runners.Forge.ReadPullRequest = func(context.Context, int) (forge.PullRequest, error) {
					return forge.PullRequest{}, errForge
				}
			})

			// Assert
			if !errors.Is(err, errForge) || len(world.posts)+len(world.merged) != 0 {
				t.Errorf("Approve = %v; want the read's failure and nothing run", err)
			}
		})
	}
}

func TestAMergeTheForgeRefusesIsReported(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	_, err := approvedWith(t, squashMerge(), world, func(runners *approval.Runners) {
		runners.Forge.Merge = func(context.Context, forge.PullRequest, forge.MergeMethod) error { return errForge }
	})

	// Assert
	if !errors.Is(err, errForge) {
		t.Errorf("Approve = %v, want the forge's refusal", err)
	}
}

// errUnconfirmed is the store failing to confirm a claim.
var errUnconfirmed = errors.New("the store could not confirm the claim")

// unconfirmingMemory takes every claim and fails to confirm it.
func unconfirmingMemory() loop.AnnounceMemory {
	return loop.AnnounceMemory{
		Claim: func(context.Context, loop.Announced) (loop.Claim, error) {
			return loop.Claim{Kind: loop.ClaimTaken, Generation: 1}, nil
		},
		Confirm: func(context.Context, loop.Announced, int) error { return errUnconfirmed },
	}
}

func TestAnApprovedAnnouncementWhoseClaimIsNotConfirmedSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	approved, err := approvedWith(t, readyAnnouncement(), world, func(runners *approval.Runners) {
		runners.Memory = unconfirmingMemory()
	})

	// Assert
	why, unconfirmed := loop.UnconfirmedReason(approved.Unconfirmed)
	if err != nil || !unconfirmed || why != errUnconfirmed.Error() || len(world.posts) != 1 {
		t.Errorf("Approve = %+v, %v after %d posts; want it posted once, its claim unconfirmed because %q",
			approved, err, len(world.posts), errUnconfirmed)
	}
}

func TestAnApprovedAnnouncementWhoseClaimIsConfirmedWarnsOfNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	approved, err := approvedWith(t, readyAnnouncement(), world, func(*approval.Runners) {})

	// Assert
	if err != nil || approved.Unconfirmed != nil || approved.Write.Decision != store.Approved {
		t.Errorf("Approve = %+v, %v; want it approved with nothing unconfirmed", approved, err)
	}
}

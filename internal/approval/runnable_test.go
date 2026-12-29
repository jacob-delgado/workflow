// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package approval_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// summaryPost is a Summary post an agent asked for.
func summaryPost() store.PendingWrite {
	return store.PendingWrite{
		Surface: "mcp", Actor: "claude-code", Write: string(tier.PostActivity), Channel: "#standup",
		Text: "Yesterday: PROJ-7 merged.", Via: slackVia,
	}
}

// whenCIPasses is the announcement, asked for once its CI passes.
func whenCIPasses() store.PendingWrite {
	write := readyAnnouncement()
	write.WhenCIPasses = true

	return write
}

// ciAt is a CheckStatus that reads state.
func ciAt(state forge.CIState) func(context.Context, forge.PullRequest, string) (forge.CI, error) {
	return func(context.Context, forge.PullRequest, string) (forge.CI, error) {
		return forge.CI{State: state}, nil
	}
}

// approvedAndRead parks write here, approves it as shown through world's
// runners changed by change, and is the write as it stands afterward and the
// error the approval answered.
func approvedAndRead(
	t *testing.T, write store.PendingWrite, world *world, change func(*approval.Runners),
) (store.PendingWrite, error) {
	t.Helper()

	kept := store.New(t.TempDir(), store.ModeWrites)
	parking := parkingIn(kept, here)
	parked := park(t, parking, write)
	runners := world.runners()
	change(&runners)

	_, err := approval.Approve(t.Context(), parking, runners, approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	after, _, readErr := kept.Parked(t.Context(), parked.ID)
	if readErr != nil {
		t.Fatalf("reading the write back: %v", readErr)
	}

	return after, err
}

func TestAWriteThatCannotRunHereIsRefusedAndStillWaits(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		write  store.PendingWrite
		change func(*approval.Runners)
		want   error
	}{
		"an announcement with no messaging": {
			write: readyAnnouncement(), change: func(r *approval.Runners) { r.Post = nil },
			want: approval.ErrCannotRunHere,
		},
		"a Summary with no messaging": {
			write: summaryPost(), change: func(r *approval.Runners) { r.Post = nil }, want: approval.ErrCannotRunHere,
		},
		"an announcement with no pull request read": {
			write: readyAnnouncement(), change: func(r *approval.Runners) { r.Forge.ReadPullRequest = nil },
			want: approval.ErrCannotRunHere,
		},
		"a merge with no pull request read": {
			write: squashMerge(), change: func(r *approval.Runners) { r.Forge.ReadPullRequest = nil },
			want: approval.ErrCannotRunHere,
		},
		"a merge with no merge": {
			write: squashMerge(), change: func(r *approval.Runners) { r.Forge.Merge = nil },
			want: approval.ErrCannotRunHere,
		},
		"an announcement posted another way": {
			write: readyAnnouncement(), change: func(r *approval.Runners) { r.Via = "Teams, by incoming webhook" },
			want: approval.ErrMessagingChanged,
		},
		"a Summary posted another way": {
			write: summaryPost(), change: func(r *approval.Runners) { r.Via = "Slack, by incoming webhook" },
			want: approval.ErrMessagingChanged,
		},
		"an announcement once CI passes, while it runs": {
			write: whenCIPasses(), change: func(r *approval.Runners) { r.Forge.CheckStatus = ciAt(forge.CIRunning) },
			want: approval.ErrCINotPassed,
		},
		"an announcement once CI passes, with none reported": {
			write: whenCIPasses(), change: func(r *approval.Runners) { r.Forge.CheckStatus = ciAt(forge.CINone) },
			want: approval.ErrCINotPassed,
		},
		"an announcement once CI passes, with no CI read": {
			write: whenCIPasses(), change: func(r *approval.Runners) { r.Forge.CheckStatus = nil },
			want: approval.ErrCannotRunHere,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := &world{head: shownHead}

			// Act
			after, err := approvedAndRead(t, tt.write, world, tt.change)

			// Assert
			if !errors.Is(err, tt.want) || len(world.posts)+len(world.merged) != 0 {
				t.Errorf("Approve = %v, posted %q, merged %v; want %v and nothing run", err, world.posts, world.merged,
					tt.want)
			}

			if after.Decision != store.Waiting {
				t.Errorf("the write is %s, want it still waiting, its approval unspent", after.Decision)
			}
		})
	}
}

func TestAnAnnouncementAskedForOnceCIPassesIsPostedOnceItHas(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	after, err := approvedAndRead(t, whenCIPasses(), world, func(*approval.Runners) {})

	// Assert
	if err != nil || len(world.posts) != 1 || after.Decision != store.Approved {
		t.Errorf("Approve = %v, posted %q, the write %s; want it approved and posted once", err, world.posts,
			after.Decision)
	}
}

func TestAMergeIsNotHeldToHowPostsGo(t *testing.T) {
	t.Parallel()

	// Arrange
	world := &world{head: shownHead}

	// Act
	_, err := approvedAndRead(t, squashMerge(), world, func(r *approval.Runners) { r.Post, r.Via = nil, "" })

	// Assert
	if err != nil || len(world.merged) != 1 {
		t.Errorf("Approve = %v, merged %v; want it merged once, whatever messaging is", err, world.merged)
	}
}

func TestViaNamesTheServiceAndHowItPosts(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		settings config.Messaging
		want     string
	}{
		"Slack by user token":  {settings: config.Messaging{Kind: config.KindSlack, ClientID: "1.2"}, want: slackVia},
		"Slack by its webhook": {settings: config.Messaging{Webhook: "team"}, want: "Slack, by incoming webhook"},
		"Teams": {
			settings: config.Messaging{Kind: config.KindTeams, Webhook: "team"}, want: "Teams, by incoming webhook",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := approval.Via(tt.settings); got != tt.want {
				t.Errorf("Via = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRefusedTellsADecisionRefusedFromAWriteThatFailed(t *testing.T) {
	t.Parallel()

	cases := map[error]bool{
		store.ErrNoPendingWrite:        true,
		store.ErrDecidedAlready:        true,
		store.ErrApprovalExpired:       true,
		store.ErrApprovalChanged:       true,
		store.ErrNothingParks:          true,
		approval.ErrAnotherRepository:  true,
		approval.ErrNotParkable:        true,
		approval.ErrParkingUnavailable: true,
		approval.ErrCannotRunHere:      true,
		approval.ErrMessagingChanged:   true,
		approval.ErrCINotPassed:        true,
		loop.ErrCIFailed:               false,
		forge.ErrHeadMoved:             false,
		errForge:                       false,
	}

	for cause, want := range cases {
		t.Run(cause.Error(), func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := approval.Refused(fmt.Errorf("approving: %w", cause)); got != want {
				t.Errorf("Refused(%v) = %v, want %v", cause, got, want)
			}
		})
	}
}

func TestAnAnnouncementOnceCIPassesWhoseCIIsUnreadIsNotDecided(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*approval.Runners){
		"its pull request unread": func(r *approval.Runners) {
			r.Forge.ReadPullRequest = func(context.Context, int) (forge.PullRequest, error) {
				return forge.PullRequest{}, errForge
			}
		},
		"its CI unread": func(r *approval.Runners) {
			r.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
				return forge.CI{}, errForge
			}
		},
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := &world{head: shownHead}

			// Act
			after, err := approvedAndRead(t, whenCIPasses(), world, change)

			// Assert
			if !errors.Is(err, errForge) || approval.Refused(err) || len(world.posts) != 0 {
				t.Errorf("Approve = %v, posted %q; want the read's failure, not a refusal, and nothing posted",
					err, world.posts)
			}

			if after.Decision != store.Waiting {
				t.Errorf("the write is %s, want it still waiting", after.Decision)
			}
		})
	}
}

func TestNoDecisionIsMadeWhereTheStoreCannotDecide(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	parked := park(t, parking, readyAnnouncement())
	parking.Decide = nil

	// Act
	_, err := approval.Reject(t.Context(), parking, parked.ID)

	// Assert
	if !errors.Is(err, approval.ErrParkingUnavailable) {
		t.Errorf("Reject = %v, want approval.ErrParkingUnavailable", err)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package approval_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

const (
	// here is the repository the approver works in, and elsewhere another.
	here      = "github.com/example/repo"
	elsewhere = "github.com/example/other"
	// shownHead is the head a parked merge was asked at.
	shownHead = "4f1c2e9a"
	// readyText is the whole text a parked announcement posts.
	readyText = "PROJ-7 is ready for review: https://github.com/example/repo/pull/7"
	// slackVia is how every post here was parked to go, and how the
	// approver's configuration posts.
	slackVia = "Slack, by user token"
)

// parkedAt is when every write here was parked.
func parkedAt() time.Time {
	return time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
}

// parkingIn is the parking of repo over kept, at a minute after parkedAt.
func parkingIn(kept store.Store, repo string) seams.Parking {
	return seams.Parking{
		Repo: repo,
		Park: func(ctx context.Context, write store.PendingWrite) (store.PendingWrite, error) {
			write.Repo, write.ParkedAt = repo, parkedAt()

			return kept.Park(ctx, write)
		},
		Waiting: func(ctx context.Context) ([]store.PendingWrite, error) {
			return kept.PendingWrites(ctx, parkedAt().Add(time.Minute))
		},
		Parked: kept.Parked,
		Decide: func(ctx context.Context, decided store.Approval) (store.PendingWrite, error) {
			decided.At = parkedAt().Add(time.Minute)

			return kept.Decide(ctx, decided)
		},
	}
}

// world is what an approval runs through, and what it did there.
type world struct {
	lock   sync.Mutex
	posts  []string
	merged []forge.PullRequest
	// head is the commit the pull request's branch is at now.
	head string
}

// runners are the world's forge, post and memory, which keeps nothing.
func (w *world) runners() approval.Runners {
	return approval.Runners{
		Forge: seams.Forge{
			ReadPullRequest: func(_ context.Context, number int) (forge.PullRequest, error) {
				return forge.PullRequest{Number: number, HeadCommit: w.head, State: forge.StateOpen}, nil
			},
			CheckStatus: func(context.Context, forge.PullRequest, string) (forge.CI, error) {
				return forge.CI{State: forge.CIPassed}, nil
			},
			Merge: func(_ context.Context, pull forge.PullRequest, _ forge.MergeMethod) error {
				w.lock.Lock()
				defer w.lock.Unlock()

				w.merged = append(w.merged, pull)

				return nil
			},
		},
		Post: func(_ context.Context, channel, text string) error {
			w.lock.Lock()
			defer w.lock.Unlock()

			w.posts = append(w.posts, channel+": "+text)

			return nil
		},
		Memory: loop.AnnounceMemory{},
		Kind:   config.KindSlack,
		Via:    slackVia,
	}
}

// park parks write in parking, failing the test when it cannot.
func park(t *testing.T, parking seams.Parking, write store.PendingWrite) store.PendingWrite {
	t.Helper()

	parked, err := parking.Park(t.Context(), write)
	if err != nil {
		t.Fatalf("parking %+v: %v", write, err)
	}

	return parked
}

// readyAnnouncement is an announcement an agent asked for.
func readyAnnouncement() store.PendingWrite {
	return store.PendingWrite{
		Surface: "web", Actor: "agent session reviewer", Write: string(tier.Announce),
		Channel: "#team", Text: readyText, Via: slackVia, Pull: 7, Head: shownHead, Moment: approval.MomentName(0),
	}
}

// squashMerge is a merge an agent asked for, at shownHead.
func squashMerge() store.PendingWrite {
	return store.PendingWrite{
		Surface: "mcp", Actor: "claude-code", Write: string(tier.MergePullRequest),
		Pull: 7, Head: shownHead, Method: string(forge.MergeSquash),
	}
}

func TestApprovingAnAnnouncementDeliversItOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}
	parked := park(t, parking, readyAnnouncement())
	shown := approval.Shown{ID: parked.ID, Digest: parked.Digest()}

	// Act
	_, first := approval.Approve(t.Context(), parking, world.runners(), shown)
	_, second := approval.Approve(t.Context(), parking, world.runners(), shown)

	// Assert
	if first != nil || !errors.Is(second, store.ErrDecidedAlready) {
		t.Errorf("approvals = %v, then %v; want the first to post and the second told it was decided", first, second)
	}

	if want := "#team: " + readyText; len(world.posts) != 1 || world.posts[0] != want {
		t.Errorf("posted %q, want %q once", world.posts, want)
	}
}

func TestApprovingAMergeRefusesAMovedHead(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: "0d9e8f7a"}
	parked := park(t, parking, squashMerge())

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	// Assert
	if !errors.Is(err, forge.ErrHeadMoved) || len(world.merged) != 0 {
		t.Errorf("Approve = %v, merged %v; want forge.ErrHeadMoved and nothing merged", err, world.merged)
	}
}

func TestApprovingAMergeMergesTheHeadShown(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}
	parked := park(t, parking, squashMerge())

	// Act
	decided, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	// Assert
	if err != nil || decided.Decision != store.Approved {
		t.Fatalf("Approve = %+v, %v; want it approved", decided, err)
	}

	if len(world.merged) != 1 || world.merged[0].Number != 7 || world.merged[0].HeadCommit != shownHead {
		t.Errorf("merged %+v, want pull request 7 once, at %s", world.merged, shownHead)
	}
}

func TestApprovingASummaryPostsItsText(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}
	parked := park(t, parking, summaryPost())

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	// Assert
	if want := "#standup: Yesterday: PROJ-7 merged."; err != nil || len(world.posts) != 1 || world.posts[0] != want {
		t.Errorf("Approve = %v, posted %q; want %q once", err, world.posts, want)
	}
}

func TestApproveRefusesAWriteOfAnotherRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	world := &world{head: shownHead}
	parked := park(t, parkingIn(kept, elsewhere), readyAnnouncement())
	parking := parkingIn(kept, here)

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	// Assert
	if !errors.Is(err, approval.ErrAnotherRepository) || len(world.posts) != 0 {
		t.Errorf("Approve = %v, posted %q; want approval.ErrAnotherRepository and nothing posted", err, world.posts)
	}

	still, _, _ := kept.Parked(t.Context(), parked.ID)
	if still.Decision != store.Waiting {
		t.Errorf("the write is %s, want it still waiting for its own repository", still.Decision)
	}
}

func TestApprovingAWriteThatChangedRunsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}
	parked := park(t, parking, readyAnnouncement())

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: "not what was shown"})

	// Assert
	if !errors.Is(err, store.ErrApprovalChanged) || len(world.posts) != 0 {
		t.Errorf("Approve = %v, posted %q; want store.ErrApprovalChanged and nothing posted", err, world.posts)
	}
}

func TestApprovingAWriteNoOneParkedIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(), approval.Shown{ID: "no-such-id", Digest: ""})

	// Assert
	if !errors.Is(err, store.ErrNoPendingWrite) {
		t.Errorf("Approve = %v, want store.ErrNoPendingWrite", err)
	}
}

func TestAWriteThatNeverParksIsNotRun(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}
	parked := park(t, parking, store.PendingWrite{Surface: "web", Actor: "agent", Write: string(tier.UpdateConfig)})

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	// Assert
	if !errors.Is(err, approval.ErrNotParkable) {
		t.Errorf("Approve = %v, want approval.ErrNotParkable", err)
	}
}

func TestRejectingRunsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	parking := parkingIn(store.New(t.TempDir(), store.ModeWrites), here)
	world := &world{head: shownHead}
	parked := park(t, parking, readyAnnouncement())

	// Act
	decided, err := approval.Reject(t.Context(), parking, parked.ID)

	// Assert
	if err != nil || decided.Decision != store.Rejected || len(world.posts) != 0 {
		t.Errorf("Reject = %+v, %v, posted %q; want it rejected and nothing posted", decided, err, world.posts)
	}
}

func TestRejectRefusesAWriteOfAnotherRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parked := park(t, parkingIn(kept, elsewhere), readyAnnouncement())

	// Act
	_, err := approval.Reject(t.Context(), parkingIn(kept, here), parked.ID)

	// Assert
	if !errors.Is(err, approval.ErrAnotherRepository) {
		t.Errorf("Reject = %v, want approval.ErrAnotherRepository", err)
	}
}

func TestWhatRunsIsWhatEverySurfaceShows(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parking := parkingIn(kept, here)
	world := &world{head: shownHead}
	planted := readyAnnouncement()
	planted.Text = "ready\x1b]0;owned\x07 for review"
	parked := park(t, parking, planted)

	// Act
	_, err := approval.Approve(t.Context(), parking, world.runners(),
		approval.Shown{ID: parked.ID, Digest: parked.Digest()})

	// Assert
	if err != nil || len(world.posts) != 1 || strings.ContainsAny(world.posts[0], "\x1b\x07") {
		t.Errorf("Approve = %v, posted %q; want the text posted as it is shown, its controls neutralized",
			err, world.posts)
	}
}

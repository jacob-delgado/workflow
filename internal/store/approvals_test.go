// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/store"
)

// readyMoment and plantedHead are the moment and the head every parked
// announcement here is at.
const (
	readyMoment = "ready"
	plantedHead = "4f1c2e9"
)

// announcement is an announcement an agent asked for at theTime, parked for
// its owner to approve.
func announcement() store.PendingWrite {
	return store.PendingWrite{
		ParkedAt: theTime(), Repo: repo, Surface: "mcp", Actor: "agent session reviewer",
		Write: "announce", Channel: "#team", Text: "PROJ-7 is ready for review: https://example/pull/7",
		Via: "slack over user token", Pull: 7, Head: plantedHead, Moment: readyMoment, WhenCIPasses: true,
	}
}

// parked parks write in kept, and is the write as it was parked.
func parked(t *testing.T, kept store.Store, write store.PendingWrite) store.PendingWrite {
	t.Helper()

	got, err := kept.Park(t.Context(), write)
	if err != nil {
		t.Fatalf("Park(%+v): %v", write, err)
	}

	return got
}

// park parks the announcement, for the failure tables.
func park(ctx context.Context, kept store.Store) (bool, error) {
	_, err := kept.Park(ctx, announcement())

	return false, err
}

// pendingWrites reads the writes waiting at theTime, for the failure tables.
func pendingWrites(ctx context.Context, kept store.Store) (bool, error) {
	waiting, err := kept.PendingWrites(ctx, theTime())

	return len(waiting) > 0, err
}

// parkedWrite reads one parked write by an id, for the failure tables.
func parkedWrite(ctx context.Context, kept store.Store) (bool, error) {
	_, found, err := kept.Parked(ctx, plantedID)

	return found, err
}

// decide rejects a write by an id, for the failure tables.
func decide(ctx context.Context, kept store.Store) (bool, error) {
	_, err := kept.Decide(ctx, store.Approval{ID: plantedID, Decision: store.Rejected, At: theTime()})

	return false, err
}

func TestAParkedWriteIsReadBackAsParked(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())

	// Act
	waiting, err := kept.PendingWrites(t.Context(), theTime().Add(time.Minute))

	// Assert
	want := announcement()
	want.ID, want.Decision = write.ID, store.Waiting

	if err != nil || write.ID == "" || !slices.Equal(waiting, []store.PendingWrite{want}) {
		t.Errorf("PendingWrites = %+v, %v; want the announcement parked, waiting, as it was asked", waiting, err)
	}
}

func TestOnlyOneApproverClaimsAPendingWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())

	const approvers = 8

	var (
		wait   sync.WaitGroup
		lock   sync.Mutex
		claims []error
	)

	// Act
	for range approvers {
		wait.Go(func() {
			_, err := kept.Decide(t.Context(), store.Approval{
				ID: write.ID, Digest: write.Digest(), Decision: store.Approved, At: theTime().Add(time.Minute),
			})

			lock.Lock()
			defer lock.Unlock()

			claims = append(claims, err)
		})
	}

	wait.Wait()

	// Assert
	taken := slices.IndexFunc(claims, func(err error) bool { return err == nil })
	others := slices.DeleteFunc(slices.Clone(claims), func(err error) bool { return err == nil })

	if taken < 0 || len(others) != approvers-1 {
		t.Fatalf("claims = %v; want exactly one approver to claim the write", claims)
	}

	for _, err := range others {
		if !errors.Is(err, store.ErrDecidedAlready) {
			t.Errorf("a second claim = %v, want store.ErrDecidedAlready", err)
		}
	}
}

func TestAnExpiredWriteCannotBeClaimed(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())

	// Act
	_, err := kept.Decide(t.Context(), store.Approval{
		ID: write.ID, Digest: write.Digest(), Decision: store.Approved, At: theTime().Add(store.ApprovalLife),
	})

	// Assert
	if !errors.Is(err, store.ErrApprovalExpired) {
		t.Errorf("Decide an hour on = %v, want store.ErrApprovalExpired", err)
	}
}

func TestAClaimWithAnotherDigestIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())
	shown := write
	shown.Text = "something else entirely"

	// Act
	_, err := kept.Decide(t.Context(), store.Approval{
		ID: write.ID, Digest: shown.Digest(), Decision: store.Approved, At: theTime(),
	})

	// Assert
	if !errors.Is(err, store.ErrApprovalChanged) {
		t.Errorf("Decide with another digest = %v, want store.ErrApprovalChanged", err)
	}

	still, found, readErr := kept.Parked(t.Context(), write.ID)
	if readErr != nil || !found || still.Decision != store.Waiting {
		t.Errorf("Parked = %+v, %v, %v; want the write still waiting", still, found, readErr)
	}
}

func TestARejectedWriteCannotBeApproved(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())

	_, err := kept.Decide(t.Context(), store.Approval{ID: write.ID, Decision: store.Rejected, At: theTime()})
	if err != nil {
		t.Fatalf("rejecting: %v", err)
	}

	// Act
	_, err = kept.Decide(t.Context(), store.Approval{
		ID: write.ID, Digest: write.Digest(), Decision: store.Approved, At: theTime(),
	})

	// Assert
	if !errors.Is(err, store.ErrDecidedAlready) {
		t.Errorf("approving a rejected write = %v, want store.ErrDecidedAlready", err)
	}
}

func TestADecidedWriteReadsAsDecided(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())
	decidedAt := theTime().Add(time.Minute)

	_, err := kept.Decide(t.Context(), store.Approval{
		ID: write.ID, Digest: write.Digest(), Decision: store.Approved, At: decidedAt,
	})
	if err != nil {
		t.Fatalf("approving: %v", err)
	}

	// Act
	got, found, err := kept.Parked(t.Context(), write.ID)
	waiting, listErr := kept.PendingWrites(t.Context(), decidedAt)

	// Assert
	if err != nil || !found || got.Decision != store.Approved || !got.DecidedAt.Equal(decidedAt) {
		t.Errorf("Parked = %+v, %v, %v; want it approved at %v", got, found, err, decidedAt)
	}

	if listErr != nil || len(waiting) != 0 {
		t.Errorf("PendingWrites = %+v, %v; want none waiting once it is decided", waiting, listErr)
	}
}

func TestAnUnknownWriteIsNoPendingWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parked(t, kept, announcement())

	// Act
	_, err := kept.Decide(t.Context(), store.Approval{ID: "no-such-id", Decision: store.Rejected, At: theTime()})

	// Assert
	if !errors.Is(err, store.ErrNoPendingWrite) {
		t.Errorf("Decide(no-such-id) = %v, want store.ErrNoPendingWrite", err)
	}
}

func TestAnExpiredWriteIsNoLongerListedAsWaiting(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	parked(t, kept, announcement())

	// Act
	waiting, err := kept.PendingWrites(t.Context(), theTime().Add(store.ApprovalLife))

	// Assert
	if err != nil || len(waiting) != 0 {
		t.Errorf("PendingWrites an hour on = %+v, %v; want none", waiting, err)
	}
}

func TestADecisionOfNoKindIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	write := parked(t, kept, announcement())

	// Act
	_, err := kept.Decide(t.Context(), store.Approval{ID: write.ID, Decision: store.Waiting, At: theTime()})

	// Assert
	if !errors.Is(err, store.ErrUnknownDecision) {
		t.Errorf("Decide(waiting) = %v, want store.ErrUnknownDecision", err)
	}
}

func TestNothingParksWithTheStoreOff(t *testing.T) {
	t.Parallel()

	cases := map[string]store.Store{
		"the store switched off": store.New(t.TempDir(), store.ModeOff),
		"a dry run's store":      store.New(t.TempDir(), store.ModeWrites).ReadOnly(),
	}

	for name, kept := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := kept.Park(t.Context(), announcement())

			// Assert
			if !errors.Is(err, store.ErrNothingParks) {
				t.Errorf("Park = %v, want store.ErrNothingParks", err)
			}
		})
	}
}

func TestADigestCoversWhatIsShownAndRun(t *testing.T) {
	t.Parallel()

	changes := map[string]func(*store.PendingWrite){
		"another repository":   func(w *store.PendingWrite) { w.Repo = "elsewhere" },
		"another write":        func(w *store.PendingWrite) { w.Write = "postActivity" },
		"another channel":      func(w *store.PendingWrite) { w.Channel = "#general" },
		"another text":         func(w *store.PendingWrite) { w.Text += "!" },
		"another pull request": func(w *store.PendingWrite) { w.Pull = 8 },
		"another head":         func(w *store.PendingWrite) { w.Head = "0000000" },
		"another moment":       func(w *store.PendingWrite) { w.Moment = "merged" },
		"another method":       func(w *store.PendingWrite) { w.Method = "squash" },
		"another way to post":  func(w *store.PendingWrite) { w.Via = "slack over incoming webhook" },
		"not waiting for CI":   func(w *store.PendingWrite) { w.WhenCIPasses = false },
		"another id":           func(w *store.PendingWrite) { w.ID = "another" },
		"a field's end moved into the next": func(w *store.PendingWrite) {
			w.Channel, w.Text = w.Channel+w.Text[:1], w.Text[1:]
		},
	}

	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			write := announcement()
			changed := write
			change(&changed)

			// Act & Assert
			if write.Digest() == changed.Digest() {
				t.Errorf("the digest did not change with the %s", name)
			}
		})
	}
}

func TestAWritePastRetentionIsPrunedOnTheNextPark(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	stale := announcement()
	stale.ParkedAt = theTime().Add(-store.AuditRetention - time.Second)
	old := parked(t, kept, stale)

	// Act
	parked(t, kept, announcement())

	// Assert
	_, found, err := kept.Parked(t.Context(), old.ID)
	if err != nil || found {
		t.Errorf("Parked(the write past retention) found %v, %v; want it pruned", found, err)
	}
}

func TestAWriteStandsAsItWasDecidedOrExpiredOnceItsHourIsUp(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		decision store.Decision
		at       time.Duration
		want     store.Decision
	}{
		"waiting within its hour": {decision: store.Waiting, at: store.ApprovalLife - time.Second, want: store.Waiting},
		"waiting past its hour":   {decision: store.Waiting, at: store.ApprovalLife, want: store.Expired},
		"approved past its hour":  {decision: store.Approved, at: 2 * store.ApprovalLife, want: store.Approved},
		"rejected past its hour":  {decision: store.Rejected, at: 2 * store.ApprovalLife, want: store.Rejected},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			write := announcement()
			write.Decision = tt.decision

			// Act
			got := write.StandsAt(theTime().Add(tt.at))

			// Assert
			if got != tt.want {
				t.Errorf("StandsAt = %q, want %q", got, tt.want)
			}
		})
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package approval runs a write an agent parked, once its owner approves it,
// in the approver's own process: an announcement, a Summary post or a
// merge, the three writes an agent is never granted that wait for their
// owner rather than being refused outright. Every surface that approves —
// the web's owner, workflow approve at a terminal — goes through it, so a
// write is decided once, of every approver asking at once, run exactly as
// its approver was shown it, and never in a repository other than the one it
// was parked in.
package approval

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
)

var (
	// ErrAnotherRepository refuses a decision on a write parked in another
	// repository than the approver's, which is decided there or not at all.
	ErrAnotherRepository = errors.New("the write was parked in another repository; decide it from there")
	// ErrNotParkable refuses to run a parked write of a kind that never
	// parks, which only a tampered store holds.
	ErrNotParkable = errors.New("only an announcement, a Summary post or a merge waits for approval")
	// ErrParkingUnavailable is a decision asked where the store is not
	// reached at all.
	ErrParkingUnavailable = errors.New("approvals are not available here")
	// ErrCannotRunHere refuses to approve a write the approver's process has
	// no way to run, before the approval is spent.
	ErrCannotRunHere = errors.New("the write cannot run here, so it was not approved")
	// ErrMessagingChanged refuses to approve a post parked to go by another
	// service, or another way, than messaging posts now, before the approval
	// is spent: what the approver was shown would not be what ran.
	ErrMessagingChanged = errors.New("messaging posts another way than when the write was parked, " +
		"so it was not approved; reject it, and ask for it again")
	// ErrCINotPassed refuses to approve an announcement asked for once its
	// CI passes while CI at its head has not, before the approval is spent.
	ErrCINotPassed = errors.New("the announcement was asked for once its CI passes, and CI at its head " +
		"has not passed yet, so it was not approved; approve it once it has")
)

// Via is how a post goes where settings send it, in words: the messaging
// service and the way it posts there. A post is parked with it, and
// approved only where messaging still posts so.
func Via(settings config.Messaging) string {
	return settings.Kind.Service() + ", by " + settings.Mode().String()
}

// Refused reports whether err refused a decision before anything ran: no
// write by that id, one decided already, past its hour, changed since it
// was shown, of another repository or of a kind that never parks, or one
// that cannot run here as it was parked. A write that ran and failed is not.
func Refused(err error) bool {
	return slices.ContainsFunc([]error{
		store.ErrNoPendingWrite, store.ErrDecidedAlready, store.ErrApprovalExpired, store.ErrApprovalChanged,
		store.ErrNothingParks, ErrAnotherRepository, ErrNotParkable, ErrParkingUnavailable, ErrCannotRunHere,
		ErrMessagingChanged, ErrCINotPassed,
	}, func(refusal error) bool { return errors.Is(err, refusal) })
}

// Shown is a parked write as its approver was shown it: its id, and the
// digest of what it would do.
type Shown struct {
	ID     string
	Digest string
}

// Runners are what an approved write runs through in the approver's
// process: the forge, which reads the pull request and its CI and merges it;
// the post to the messaging service; the store's claims an announcement
// takes, so one is posted once across every process; the service a Summary
// is rendered for; and how messaging posts there now (Via).
type Runners struct {
	Forge  seams.Forge
	Post   func(ctx context.Context, channel, text string) error
	Memory loop.AnnounceMemory
	Kind   config.MessagingKind
	Via    string
}

// Approved is a write approved and run: the write as decided, and, for an
// announcement that went out but whose claim the store could not confirm,
// why, which every surface warns of as it does of its own announcement's.
type Approved struct {
	Write       store.PendingWrite
	Unconfirmed error
}

// Approve decides the write shown, parked in parking's repository, approved,
// and runs it: once, of every approver asking at once, and only while it
// reads as it was shown. A write that cannot run here as it was parked is
// refused before its approval is spent, and still waits. It answers the
// write decided, and why the write failed where it ran and failed: the
// approval is spent then.
func Approve(ctx context.Context, parking seams.Parking, runners Runners, shown Shown) (Approved, error) {
	parked, err := refusedHere(ctx, parking, shown.ID)
	if err != nil {
		return Approved{}, err
	}

	err = runnable(ctx, runners, parked)
	if err != nil {
		return Approved{}, err
	}

	decided, err := parking.Decide(ctx, store.Approval{ID: shown.ID, Digest: shown.Digest, Decision: store.Approved})
	if err != nil {
		return Approved{}, fmt.Errorf("approving the write: %w", err)
	}

	err = run(ctx, runners, decided)
	if _, unconfirmed := loop.UnconfirmedReason(err); unconfirmed {
		return Approved{Write: decided, Unconfirmed: err}, nil
	}

	return Approved{Write: decided, Unconfirmed: nil}, err
}

// Reject decides the write parked by writeID, in parking's repository,
// rejected: nothing runs.
func Reject(ctx context.Context, parking seams.Parking, writeID string) (store.PendingWrite, error) {
	_, err := refusedHere(ctx, parking, writeID)
	if err != nil {
		return store.PendingWrite{}, err
	}

	decided, err := parking.Decide(ctx, store.Approval{ID: writeID, Digest: "", Decision: store.Rejected})
	if err != nil {
		return store.PendingWrite{}, fmt.Errorf("rejecting the write: %w", err)
	}

	return decided, nil
}

// refusedHere is the write parked by writeID, or why it cannot be decided
// from parking's repository: none is parked by that id, it was parked in
// another repository, or it is of a kind that never parks.
func refusedHere(ctx context.Context, parking seams.Parking, writeID string) (store.PendingWrite, error) {
	if parking.Parked == nil || parking.Decide == nil {
		return store.PendingWrite{}, ErrParkingUnavailable
	}

	parked, found, err := parking.Parked(ctx, writeID)
	if err != nil {
		return store.PendingWrite{}, fmt.Errorf("reading the write parked: %w", err)
	}

	switch {
	case !found:
		return store.PendingWrite{}, store.ErrNoPendingWrite
	case parked.Repo != parking.Repo:
		return store.PendingWrite{}, ErrAnotherRepository
	case !parked.Write.Parks():
		return store.PendingWrite{}, fmt.Errorf("%w, not %s", ErrNotParkable, parked.Write)
	default:
		return parked, nil
	}
}

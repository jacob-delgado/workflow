// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package seams

import (
	"context"

	"github.com/jacob-delgado/workflow/internal/store"
)

// Parking is where a write an agent asked for past what it was granted
// waits for its owner, in the store: this repository's writes waiting, and
// any one by its id, so an approver elsewhere is told whose it is. Its
// functions are nil where the store is not reached at all; a store that
// keeps nothing parks nothing, store.ErrNothingParks.
type Parking struct {
	// Repo is this repository's credential-free key, which a write parked
	// here names.
	Repo string
	// Park keeps write waiting, stamped with this repository and the time,
	// its text neutralized as it goes in, and answers it as kept.
	Park func(ctx context.Context, write store.PendingWrite) (store.PendingWrite, error)
	// Waiting is every write parked in this repository still waiting, the
	// oldest first.
	Waiting func(ctx context.Context) ([]store.PendingWrite, error)
	// Parked is the write parked by id, in any repository, however it
	// stands, and whether there is one.
	Parked func(ctx context.Context, id string) (store.PendingWrite, bool, error)
	// Decide approves or rejects the write approval names, stamped with the
	// time, once, of every approver asking at once.
	Decide func(ctx context.Context, approval store.Approval) (store.PendingWrite, error)
}

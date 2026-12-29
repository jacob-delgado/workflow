// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"context"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// runnable is why parked cannot run through runners here as it was parked,
// if it cannot, checked before its approval is spent, so a write the
// approver's process has no way to run still waits for one that has: a post
// with no messaging set up, or one parked to go another way than messaging
// posts now; a merge or an announcement with no forge to read its pull
// request or merge it; and an announcement asked for once its CI passes,
// while CI at its head has not.
func runnable(ctx context.Context, runners Runners, parked store.PendingWrite) error {
	write := tier.Write(parked.Write)
	if write == tier.MergePullRequest {
		return mergeRunnable(runners)
	}

	err := postRunnable(runners, parked)
	if err != nil || write != tier.Announce {
		return err
	}

	return announceRunnable(ctx, runners, parked)
}

// postRunnable is why the post parked cannot go through runners here, if it
// cannot.
func postRunnable(runners Runners, parked store.PendingWrite) error {
	if runners.Post == nil {
		return fmt.Errorf("%w: no messaging is set up here to post it", ErrCannotRunHere)
	}

	if runners.Via != parked.Via {
		return fmt.Errorf("%w: it was parked to go to %s, and messaging posts to %s now",
			ErrMessagingChanged, parked.Via, runners.Via)
	}

	return nil
}

// mergeRunnable is why a merge cannot run through runners here, if it
// cannot.
func mergeRunnable(runners Runners) error {
	if runners.Forge.ReadPullRequest == nil || runners.Forge.Merge == nil {
		return fmt.Errorf("%w: no forge is set up here to merge it", ErrCannotRunHere)
	}

	return nil
}

// announceRunnable is why the announcement parked cannot go through runners
// here, if it cannot: no forge to read its pull request, or, asked for once
// its CI passes, CI at its head that has not passed or cannot be read.
func announceRunnable(ctx context.Context, runners Runners, parked store.PendingWrite) error {
	if runners.Forge.ReadPullRequest == nil || (parked.WhenCIPasses && runners.Forge.CheckStatus == nil) {
		return fmt.Errorf("%w: no forge is set up here to read its pull request", ErrCannotRunHere)
	}

	if !parked.WhenCIPasses {
		return nil
	}

	pull, err := readPull(ctx, runners, parked.Pull)
	if err != nil {
		return err
	}

	checks, err := runners.Forge.CheckStatus(ctx, pull, parked.Head)
	if err != nil {
		return fmt.Errorf("reading the CI of the announcement approved: %w", err)
	}

	if checks.State != forge.CIPassed {
		return fmt.Errorf("%w: it reads %s", ErrCINotPassed, checks.State.Word())
	}

	return nil
}

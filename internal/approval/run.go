// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"context"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// The names a parked announcement keeps its moment by.
const (
	readyName  = "ready"
	mergedName = "merged"
)

// MomentName is the name a parked announcement keeps moment by.
func MomentName(moment messaging.Moment) string {
	if moment == messaging.MomentMerged {
		return mergedName
	}

	return readyName
}

// MomentOf is the moment the announcement write parked keeps, and whether
// it keeps one this build names.
func MomentOf(write store.PendingWrite) (messaging.Moment, bool) {
	switch write.Moment {
	case readyName:
		return messaging.MomentReady, true
	case mergedName:
		return messaging.MomentMerged, true
	default:
		return messaging.MomentReady, false
	}
}

// run runs the write approved through runners. Parkable writes alone reach
// it, since Approve refused any other, so a merge is any write that is
// neither an announcement nor a Summary post.
func run(ctx context.Context, runners Runners, approved store.PendingWrite) error {
	// What runs is neutralized as every surface shows it, so a write planted
	// in the store with a control in it runs as its approver read it.
	approved.Channel, approved.Text = sanitize.Line(approved.Channel), sanitize.Text(approved.Text)
	write := approved.Write

	if write == tier.Announce {
		return announce(ctx, runners, approved)
	}

	if write == tier.PostActivity {
		return loop.PostSummary(ctx, runners.Post, runners.Kind, approved.Channel, approved.Text)
	}

	return merge(ctx, runners, approved)
}

// errNoMoment is a parked announcement whose moment no build names, which
// only a tampered store holds.
var errNoMoment = fmt.Errorf("%w: the announcement names no moment", ErrNotParkable)

// announce delivers the announcement approved, as it was shown, through the
// CI gate and the store's claim, so one already posted elsewhere is not
// posted again: why it did not go, or loop.ErrUnconfirmed for one that went
// whose claim the store could not confirm.
func announce(ctx context.Context, runners Runners, approved store.PendingWrite) error {
	moment, named := MomentOf(approved)
	if !named {
		return errNoMoment
	}

	pull, err := readPull(ctx, runners, approved.Pull)
	if err != nil {
		return err
	}

	delivery := loop.Delivery{
		Channel: approved.Channel, Text: approved.Text, Pull: pull, Head: approved.Head, Moment: moment,
		Mentions: messaging.Mentions{},
	}

	_, err = loop.Deliver(ctx, loop.DeliverSeams{Post: runners.Post, CheckCI: runners.Forge.CheckStatus},
		runners.Memory, delivery)

	return err
}

// merge merges the pull request approved by its method, only at the head
// its approver was shown, through the forge runnable found before the
// approval was spent: refused at once when its branch has moved on, and by
// the forge when it moves on meanwhile.
func merge(ctx context.Context, runners Runners, approved store.PendingWrite) error {
	pull, err := readPull(ctx, runners, approved.Pull)
	if err != nil {
		return err
	}

	if pull.HeadCommit != approved.Head {
		return forge.ErrHeadMoved
	}

	err = runners.Forge.Merge(ctx, pull, forge.MergeMethod(approved.Method))
	if err != nil {
		return fmt.Errorf("merging the pull request approved: %w", err)
	}

	return nil
}

// readPull is the pull request numbered number, read afresh, through the
// forge runnable found before the approval was spent.
func readPull(ctx context.Context, runners Runners, number int) (forge.PullRequest, error) {
	pull, err := runners.Forge.ReadPullRequest(ctx, number)
	if err != nil {
		return forge.PullRequest{}, fmt.Errorf("reading the pull request approved: %w", err)
	}

	return pull, nil
}

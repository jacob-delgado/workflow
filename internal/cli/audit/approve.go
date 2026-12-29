// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// NewApproveCmd builds `workflow approve`, which asks at prompt.
func NewApproveCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:         "approve ID",
		Annotations: cmdkit.Makes(tier.ApproveWrite),
		Short:       "Approve a write an agent parked, at a terminal, and run it as shown",
		Long: "Show the write an agent parked under ID whole, then ask, at a terminal, whether to\n" +
			"approve it: approved, it runs here once, exactly as shown — the announcement or the\n" +
			"Summary posted where it says, or the pull request merged only at the head it names.\n" +
			"There is no --yes, and with no terminal to answer at nothing is approved: an\n" +
			"agent's write is approved by the person at one, never by a program. A write\n" +
			"parked in another repository is refused; approve it from there.",
		Example: cmdkit.Examples(
			`workflow approvals && workflow approve K7QF2M9XWA   # read what waits, then approve one`,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return decide(cmd, prompt, args[0], approving())
		},
	}
}

// NewRejectCmd builds `workflow reject`, which asks at prompt.
func NewRejectCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:         "reject ID",
		Annotations: cmdkit.Makes(tier.RejectWrite),
		Short:       "Reject a write an agent parked, at a terminal; nothing runs",
		Long: "Show the write an agent parked under ID whole, then ask, at a terminal, whether to\n" +
			"reject it: rejected, it never runs. There is no --yes, and with no terminal to\n" +
			"answer at nothing is rejected. A write parked in another repository is refused;\n" +
			"reject it from there.",
		Example: cmdkit.Examples(`workflow reject K7QF2M9XWA          # it never runs`),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return decide(cmd, prompt, args[0], rejecting())
		},
	}
}

// decision is approve's or reject's part of deciding a write: the question
// asked, what a declined answer says, the write it records itself as, and
// how it decides.
type decision struct {
	question string
	declined string
	write    tier.Write
	decide   func(cmd *cobra.Command, conn cmdkit.Connection, shown store.PendingWrite) (decided, error)
}

// decided is what a decision made says: the note that it was made, and a
// warning after it, or none.
type decided struct {
	said    string
	warning string
}

// approving is approve's part: the write runs once approved.
func approving() decision {
	return decision{
		question: "Approve it, and run it as shown?",
		declined: "Not approved; it still waits.",
		write:    tier.ApproveWrite,
		decide: func(cmd *cobra.Command, conn cmdkit.Connection, shown store.PendingWrite) (decided, error) {
			approved, err := approval.Approve(cmd.Context(), conn.Deps.Store.Parking, approvalRunners(conn),
				approval.Shown{ID: shown.ID, Digest: shown.Digest()})
			if err != nil {
				return decided{}, fmt.Errorf("approving %s: %w", shown.ID, err)
			}

			return decided{said: "Approved " + shown.ID + "; it ran as shown.", warning: unconfirmed(approved)}, nil
		},
	}
}

// rejecting is reject's part: nothing runs.
func rejecting() decision {
	return decision{
		question: "Reject it? It never runs.",
		declined: "Not rejected; it still waits.",
		write:    tier.RejectWrite,
		decide: func(cmd *cobra.Command, conn cmdkit.Connection, shown store.PendingWrite) (decided, error) {
			_, err := approval.Reject(cmd.Context(), conn.Deps.Store.Parking, shown.ID)
			if err != nil {
				return decided{}, fmt.Errorf("rejecting %s: %w", shown.ID, err)
			}

			return decided{said: "Rejected " + shown.ID + "; nothing ran.", warning: ""}, nil
		},
	}
}

// unconfirmed is the warning an approved announcement that went out, but
// whose claim the store could not confirm, earns, as workflow announce
// warns of its own; "" for any other write approved.
func unconfirmed(approved approval.Approved) string {
	why, unconfirmed := loop.UnconfirmedReason(approved.Unconfirmed)
	if !unconfirmed {
		return ""
	}

	return loop.UnconfirmedWarning + " " + sanitize.Line(why)
}

// decide shows the write parked by writeID whole, asks the person at prompt as
// the decision asks, and decides it so, recording the decision in the
// audit, as refused where it was refused before anything ran. A write parked
// in another repository, none, or one no longer waiting is refused before
// anything is shown; with no terminal to answer at, nothing is decided.
func decide(cmd *cobra.Command, prompt cmdkit.Prompt, writeID string, chosen decision) error {
	conn, err := cmdkit.Connect(cmd)
	if err != nil {
		return err
	}
	defer conn.CloseLog()

	shown, err := parkedHere(cmd, conn.Deps.Store.Parking, writeID)
	if err != nil {
		return err
	}

	out := cmdkit.OutputOf(cmd)
	showWrite(out.Artifact, shown, conn.Config.Messaging, time.Now().Location())

	ok, err := cmdkit.Confirm(prompt, chosen.question)
	if errors.Is(err, cmdkit.ErrNoTerminal) {
		return atATerminal()
	}

	if err != nil || !ok {
		out.Notes.Note(chosen.declined)

		return err
	}

	made, err := chosen.decide(cmd, conn, shown)
	conn.Auditing(out.Notes)(cmd.Context(), seams.Written{
		Surface: seams.OnCommandLine, Actor: "", Write: chosen.write, Subject: writeID, Outcome: decisionOutcome(err),
	})

	if err != nil {
		return err
	}

	out.Notes.Note(made.said)

	if made.warning != "" {
		out.Notes.Warn(made.warning)
	}

	return nil
}

// decisionOutcome is how a decision that returned err went, as the audit
// records it: refused where it was refused before anything ran, and
// otherwise done or failed.
func decisionOutcome(err error) seams.Outcome {
	if approval.Refused(err) {
		return seams.WriteRefused
	}

	return seams.OutcomeOf(err)
}

// parkedHere is the write parked by writeID in parking's repository, still
// waiting, refused where none is, where it was parked in another, or where
// it was decided already or waited past its hour.
func parkedHere(cmd *cobra.Command, parking seams.Parking, writeID string) (store.PendingWrite, error) {
	// The command line's store is always wired, so Parked is always there.
	parked, found, err := parking.Parked(cmd.Context(), writeID)
	if err != nil {
		return store.PendingWrite{}, fmt.Errorf("reading the write parked: %w", err)
	}

	if !found {
		return store.PendingWrite{}, fmt.Errorf("%w: %s", store.ErrNoPendingWrite, writeID)
	}

	if parked.Repo != parking.Repo {
		return store.PendingWrite{}, fmt.Errorf("%w: %s", approval.ErrAnotherRepository, writeID)
	}

	return parked, stillWaiting(parked, writeID)
}

// stillWaiting refuses the write parked by writeID where it no longer waits:
// decided already, or past its hour.
func stillWaiting(parked store.PendingWrite, writeID string) error {
	standing := parked.StandsAt(time.Now())
	if standing == store.Waiting {
		return nil
	}

	if standing == store.Expired {
		return fmt.Errorf("%w: %s", store.ErrApprovalExpired, writeID)
	}

	return fmt.Errorf("%w: %s", store.ErrDecidedAlready, writeID)
}

// atATerminal is a decision asked with no terminal to answer it, which only
// the person at one may make: no --yes or piped answer stands in for theirs.
func atATerminal() error {
	return fmt.Errorf("%w; run it at a terminal: an agent's write is approved or rejected by the person at one, "+
		"never by a program", cmdkit.ErrNoTerminal)
}

// approvalMemory is the store's claims an approved announcement takes, as
// workflow announce takes them.
func approvalMemory(kept seams.Store) loop.AnnounceMemory {
	return loop.AnnounceMemory{
		Recorded: kept.Announced, Claim: kept.ClaimAnnounce, Confirm: kept.ConfirmAnnounce,
		Release: kept.ReleaseAnnounce, Reclaim: kept.ReclaimAnnounce, RecordGroups: nil,
	}
}

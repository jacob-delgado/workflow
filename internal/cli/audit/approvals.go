// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// NewApprovalsCmd builds `workflow approvals`.
func NewApprovalsCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:         "approvals",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "List the writes an agent parked in this repository, waiting for your approval",
		Long: "List each announcement, Summary post or merge an agent session or workflow mcp\n" +
			"asked for in this repository past what it was granted, parked for you rather than\n" +
			"made, the oldest first: its id, the write and who asked for it where, until when it\n" +
			"waits, and everything it would do, a post's whole text and where it goes among it.\n" +
			"workflow approve ID runs one, and workflow reject ID drops it. --json prints them\n" +
			"as one JSON object.",
		Example: cmdkit.Examples(
			`workflow approvals                  # what waits for you here`,
			`workflow approvals --json | jq -r '.approvals[].id'`,
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listApprovals(cmd, asJSON)
		},
	}

	cmdkit.AddJSONFlag(cmd, &asJSON, "print the writes waiting as JSON")

	return cmd
}

// listApprovals prints the writes waiting in the repository the command runs
// in, as prose or JSON.
func listApprovals(cmd *cobra.Command, asJSON bool) error {
	conn, err := cmdkit.Connect(cmd)
	if err != nil {
		return err
	}
	defer conn.CloseLog()

	waiting, err := waitingIn(cmd.Context(), conn.Deps.Store.Parking)
	if err != nil {
		return err
	}

	out := cmdkit.OutputOf(cmd)
	if asJSON {
		return cmdkit.EncodeJSON(out.Artifact, approvalsOf(waiting, conn.Config.Messaging))
	}

	if len(waiting) == 0 {
		out.Notes.Note("Nothing waits for approval in this repository.")

		return nil
	}

	zone := time.Now().Location()

	for _, write := range waiting {
		showWrite(out.Artifact, write, conn.Config.Messaging, zone)
	}

	return nil
}

// waitingIn is the writes parked waiting in parking's repository. The
// command line's store is always wired, so its parking is always there: a
// store that keeps nothing answers none.
func waitingIn(ctx context.Context, parking seams.Parking) ([]store.PendingWrite, error) {
	waiting, err := parking.Waiting(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the writes waiting for approval: %w", err)
	}

	return waiting, nil
}

// showWrite writes write as its approver reads it: its id, the write and its
// tier, who asked where, and until when it waits, in zone; then what it
// would do, an announcement's pull request, moment and the head its CI gate
// reads, and whether it waits for that CI to pass, a post's destination and
// its whole text indented, or a merge's pull request, method and head. Each
// was read back from disk, so it is neutralized before it reaches the
// terminal, as what runs is.
func showWrite(out io.Writer, write store.PendingWrite, settings config.Messaging, zone *time.Location) {
	fmt.Fprintf(out, "%s  %s (%s)  asked by %s on %s; waits until %s\n",
		sanitize.Line(write.ID), sanitize.Line(string(write.Write)), write.Write.Tier(),
		sanitize.Line(write.Actor), sanitize.Line(write.Surface), write.Expires().In(zone).Format(shownAt))

	if write.Write == tier.MergePullRequest {
		fmt.Fprintf(out, "  merges #%d by %s, only while its branch is at %s\n",
			write.Pull, sanitize.Line(write.Method), sanitize.Line(write.Head))

		return
	}

	if write.Write == tier.Announce {
		fmt.Fprintf(out, "  %s\n", announcing(write))
	}

	fmt.Fprintf(out, "  posts to %s:\n", destinationOf(write, settings))

	for line := range strings.SplitSeq(sanitize.Text(write.Text), "\n") {
		fmt.Fprintln(out, "    "+line)
	}
}

// announcing is what an announcement parked announces, in words: its pull
// request and moment, and the head its CI gate reads, only once CI has
// passed there where it was asked for so.
func announcing(write store.PendingWrite) string {
	moment := "ready for review"
	if named, _ := approval.MomentOf(write); named == messaging.MomentMerged {
		moment = "merged"
	}

	head := sanitize.Line(write.Head)
	if write.WhenCIPasses {
		return fmt.Sprintf("announces #%d as %s, and posts only once CI has passed at %s", write.Pull, moment, head)
	}

	return fmt.Sprintf("announces #%d as %s, its CI read at %s", write.Pull, moment, head)
}

// destinationOf is where a post write would go, in words: its channel, or
// where the configuration sends a post that names none, or a webhook's own
// channel whatever it names, since a webhook posts nowhere else.
func destinationOf(write store.PendingWrite, settings config.Messaging) string {
	if write.Channel != "" && settings.Mode() != config.MessagingWebhook {
		return sanitize.Line(write.Channel)
	}

	return settings.Target()
}

// approvalsReport is what approvals --json prints: the writes waiting, the
// oldest first.
type approvalsReport struct {
	Approvals []pendingWrite `json:"approvals"`
}

// pendingWrite is one write waiting, as --json prints it.
type pendingWrite struct {
	ID          string    `json:"id"`
	Write       string    `json:"write"`
	Tier        string    `json:"tier"`
	Surface     string    `json:"surface"`
	Actor       string    `json:"actor"`
	ParkedAt    time.Time `json:"parked_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	Destination string    `json:"destination"`
	Text        string    `json:"text"`
	Pull        int       `json:"pull"`
	Head        string    `json:"head"`
	Moment      string    `json:"moment"`
	WhenCI      bool      `json:"when_ci_passes"`
	Method      string    `json:"method"`
	Digest      string    `json:"digest"`
}

// approvalsOf is waiting as --json prints it, each read back from disk and
// so neutralized.
func approvalsOf(waiting []store.PendingWrite, settings config.Messaging) approvalsReport {
	listed := make([]pendingWrite, 0, len(waiting))

	for _, write := range waiting {
		destination := ""
		if write.Write != tier.MergePullRequest {
			destination = destinationOf(write, settings)
		}

		listed = append(listed, pendingWrite{
			ID: sanitize.Line(write.ID), Write: sanitize.Line(string(write.Write)), Tier: write.Write.Tier().String(),
			Surface: sanitize.Line(write.Surface), Actor: sanitize.Line(write.Actor), ParkedAt: write.ParkedAt.UTC(),
			ExpiresAt: write.Expires().UTC(), Destination: destination, Text: sanitize.Text(write.Text),
			Pull: write.Pull, Head: sanitize.Line(write.Head), Moment: sanitize.Line(write.Moment),
			WhenCI: write.WhenCIPasses, Method: sanitize.Line(write.Method), Digest: write.Digest(),
		})
	}

	return approvalsReport{Approvals: listed}
}

// approvalRunners are what an approved write runs through on the command
// line: the forge, the post where messaging is set up, the store's claims,
// the service a Summary is rendered for, and how messaging posts now.
func approvalRunners(conn cmdkit.Connection) approval.Runners {
	deps := conn.Deps
	runners := approval.Runners{
		Forge: deps.Forge, Post: nil, Kind: conn.Config.Messaging.Kind,
		Memory: approvalMemory(deps.Store), Via: approval.Via(conn.Config.Messaging),
	}

	if conn.Config.Messaging.Mode() != config.MessagingNone {
		runners.Post = deps.Messaging.Post
	}

	return runners
}

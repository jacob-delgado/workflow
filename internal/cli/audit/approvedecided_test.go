// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// shownHead is the head an announcement here was parked at.
const shownHead = "4f1c2e9a7b3d"

// announcementOnceCIPasses is an announcement of #42 an agent asked for
// once its CI passes.
func announcementOnceCIPasses() store.PendingWrite {
	return store.PendingWrite{
		Surface: "web", Actor: "agent session claude", Write: string(tier.Announce), Channel: "#dev",
		Text: "PROJ-42 is ready for review", Via: hookVia, Pull: 42, Head: shownHead, Moment: "ready",
		WhenCIPasses: true,
	}
}

// keptUnder is the store a run with home keeps.
func keptUnder(t *testing.T, home string) store.Store {
	t.Helper()

	dir, err := clitest.StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	return store.New(dir, store.ModeWrites)
}

func TestApproveRefusesAWriteDecidedAlreadyBeforeShowingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	_, err := keptUnder(t, place.Home).Decide(t.Context(),
		store.Approval{ID: parked.ID, Decision: store.Rejected, At: time.Now()})
	if err != nil {
		t.Fatalf("rejecting: %v", err)
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approve", parked.ID)

	// Assert
	if !errors.Is(err, store.ErrDecidedAlready) || printed.Stdout != "" {
		t.Fatalf("approve of a write rejected = %v, printed %q; want store.ErrDecidedAlready, nothing shown",
			err, printed.Stdout)
	}

	wantExit(t, err, 4)
}

func TestRejectRefusesAWritePastItsHourBeforeShowingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	stale := summaryPost()
	stale.Repo, stale.ParkedAt = ownerRepo, time.Now().Add(-2*store.ApprovalLife)

	parked, err := keptUnder(t, place.Home).Park(t.Context(), stale)
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "reject", parked.ID)

	// Assert
	if !errors.Is(err, store.ErrApprovalExpired) || printed.Stdout != "" {
		t.Fatalf("reject of a write past its hour = %v, printed %q; want store.ErrApprovalExpired, nothing shown",
			err, printed.Stdout)
	}

	wantExit(t, err, 4)
}

func TestAnApprovalRefusedIsAuditedAsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	elsewhere := summaryPost()
	elsewhere.Via = "Teams, by incoming webhook"
	parked := parkedUnder(t, place.Home, ownerRepo, elsewhere)

	var asked []string

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.Answering("y", &asked), "approve", parked.ID)

	// Assert
	if !errors.Is(err, approval.ErrMessagingChanged) || len(hook.Posted()) != 0 {
		t.Fatalf("approve of a post parked for Teams = %v, posted %q; want approval.ErrMessagingChanged, nothing posted",
			err, hook.Posted())
	}

	wantExit(t, err, 4)

	written, err := keptUnder(t, place.Home).WritesSince(t.Context(), time.Now().Add(-time.Hour))
	if err != nil || len(written) != 1 || written[0].Outcome != store.AuditRefused ||
		written[0].Write != string(tier.ApproveWrite) {
		t.Errorf("the audit = %+v (%v), want the approval recorded once, refused", written, err)
	}

	if decision := standing(t, place.Home, parked.ID); decision != store.Waiting {
		t.Errorf("the write is %s, want it still waiting, its approval unspent", decision)
	}
}

func TestApproveShowsAnAnnouncementsPullRequestMomentAndCIGate(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	parked := parkedUnder(t, place.Home, ownerRepo, announcementOnceCIPasses())

	var asked []string

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.Answering("n", &asked), "approve", parked.ID)

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, "announces #42 as ready for review") ||
		!strings.Contains(printed.Stdout, "only once CI has passed at 4f1c2e9") {
		t.Errorf("approve = %v, printed:\n%s\nwant the pull request, its moment and the CI it waits for shown",
			err, printed.Stdout)
	}
}

func TestApprovalsJSONSaysWhetherAnAnnouncementWaitsForCI(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	parkedUnder(t, place.Home, ownerRepo, announcementOnceCIPasses())

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), listing, "--json")

	// Assert
	var listed struct {
		Approvals []struct {
			Pull         int    `json:"pull"`
			Moment       string `json:"moment"`
			WhenCIPasses bool   `json:"when_ci_passes"`
		} `json:"approvals"`
	}

	decodeErr := json.Unmarshal([]byte(printed.Stdout), &listed)
	if err != nil || decodeErr != nil || len(listed.Approvals) != 1 || !listed.Approvals[0].WhenCIPasses ||
		listed.Approvals[0].Pull != 42 {
		t.Errorf("approvals --json = %v (%v), printed %s; want the announcement of #42, waiting for CI",
			err, decodeErr, printed.Stdout)
	}
}

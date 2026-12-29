// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// errInterrupted is a prompt that failed as it was read.
var errInterrupted = errors.New("the prompt was interrupted")

// listing is the command that lists the writes waiting.
const listing = "approvals"

// squashMerge is a merge of #42 an agent asked for over MCP.
func squashMerge() store.PendingWrite {
	merge := summaryPost()
	merge.Write, merge.Text, merge.Via = string(tier.MergePullRequest), "", ""
	merge.Pull, merge.Head, merge.Method = 42, shownHead, string(forge.MergeSquash)

	return merge
}

// readsOfParked are the commands that read the writes parked, approvals and
// approve, each with its arguments.
func readsOfParked() map[string][]string {
	return map[string][]string{listing: {listing}, "approve": {"approve", "K7QF2M9XWA"}}
}

// unreadableAudit is a run's place, on GitHub, whose store's audit.db is
// not a database.
func unreadableAudit(t *testing.T) clitest.Place {
	t.Helper()

	place := approving(t, clitest.NewCapturingWebhook(t))

	dir, err := clitest.StoreDir(place.Home)
	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(dir, 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "audit.db"), []byte("not a database, but long enough to say so"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	return place
}

// unparsable is a run's place in a repository whose file does not parse.
func unparsable(t *testing.T) clitest.Place {
	t.Helper()

	repo := clitest.RepoWithRemote(t, "https://github.com/owner/repo.git")
	clitest.WriteFile(t, clitest.Home(t), `{"messaging":`)

	return clitest.Place{Dir: repo, Home: clitest.Home(t)}
}

func TestApprovalsAndApproveRefuseAFileThatDoesNotParse(t *testing.T) {
	t.Parallel()

	for name, args := range readsOfParked() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := clitest.RunStreamsAt(t, unparsable(t), clitest.UnusedPrompt(t), args...)

			// Assert
			wantExit(t, err, 3)
		})
	}
}

func TestApprovalsAndApproveSayWhyTheParkedWritesCouldNotBeRead(t *testing.T) {
	t.Parallel()

	for name, args := range readsOfParked() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			printed, err := clitest.RunStreamsAt(t, unreadableAudit(t), clitest.UnusedPrompt(t), args...)

			// Assert
			if err == nil || !strings.Contains(err.Error(), "not a database") || printed.Stdout != "" {
				t.Errorf("%s = %v, printed %q; want the parked writes' read refused, nothing shown",
					name, err, printed.Stdout)
			}
		})
	}
}

func TestAnInterruptedQuestionDecidesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())
	interrupted := cmdkit.Prompt{
		Line:   func(string) (string, error) { return "", errInterrupted },
		Secret: func(string) (string, error) { return "", errInterrupted },
	}

	// Act
	_, err := clitest.RunStreamsAt(t, place, interrupted, "approve", parked.ID)

	// Assert
	if !errors.Is(err, errInterrupted) || standing(t, place.Home, parked.ID) != store.Waiting {
		t.Errorf("an interrupted approve = %v, want the prompt's failure and the write still waiting", err)
	}
}

func TestARejectionAnotherApproverMadeWhileAskedIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())
	elsewhere := cmdkit.Prompt{
		Line: func(string) (string, error) {
			_, err := keptUnder(t, place.Home).Decide(t.Context(),
				store.Approval{ID: parked.ID, Decision: store.Rejected, At: time.Now()})

			return "y", err
		},
		Secret: func(string) (string, error) { return "", errInterrupted },
	}

	// Act
	_, err := clitest.RunStreamsAt(t, place, elsewhere, "reject", parked.ID)

	// Assert
	if !errors.Is(err, store.ErrDecidedAlready) {
		t.Errorf("reject of a write rejected meanwhile = %v, want store.ErrDecidedAlready", err)
	}

	wantExit(t, err, 4)
}

func TestApproveOfAPostWithNoMessagingSetUpLeavesItWaiting(t *testing.T) {
	t.Parallel()

	// Arrange
	place := clitest.Place{Dir: clitest.RepoWithRemote(t, "https://github.com/owner/repo.git"), Home: clitest.Home(t)}
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	var asked []string

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.Answering("y", &asked), "approve", parked.ID)

	// Assert
	if !errors.Is(err, approval.ErrCannotRunHere) || standing(t, place.Home, parked.ID) != store.Waiting {
		t.Errorf("approve with no messaging = %v, want approval.ErrCannotRunHere and the write still waiting", err)
	}

	wantExit(t, err, 3)
}

func TestApprovalsShowsAMergeAndAMergedAnnouncement(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	merged := announcementOnceCIPasses()
	merged.Moment, merged.WhenCIPasses = "merged", false

	parkedUnder(t, place.Home, ownerRepo, squashMerge())
	parkedUnder(t, place.Home, ownerRepo, merged)

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), listing)

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, "merges #42 by squash, only while its branch is at "+shownHead) ||
		!strings.Contains(printed.Stdout, "announces #42 as merged, its CI read at "+shownHead) {
		t.Errorf("approvals = %v, printed:\n%s\nwant the merge and the merged announcement shown", err, printed.Stdout)
	}
}

func TestApprovalsJSONGivesAMergeNoDestination(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	parkedUnder(t, place.Home, ownerRepo, squashMerge())

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), listing, "--json")

	// Assert
	var listed struct {
		Approvals []struct {
			Destination string `json:"destination"`
			Method      string `json:"method"`
		} `json:"approvals"`
	}

	decodeErr := json.Unmarshal([]byte(printed.Stdout), &listed)
	if err != nil || decodeErr != nil || len(listed.Approvals) != 1 || listed.Approvals[0].Destination != "" ||
		listed.Approvals[0].Method != string(forge.MergeSquash) {
		t.Errorf("approvals --json = %v (%v), printed %s; want the merge by squash, with no destination",
			err, decodeErr, printed.Stdout)
	}
}

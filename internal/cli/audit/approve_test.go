// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// ownerRepo is the key of the repository the tests here approve in.
const ownerRepo = "github.com/owner/repo"

// summaryText is the Summary an agent asked to post.
const summaryText = "# 2026-12-28\n\n- merged PROJ-7 Redact tokens in the log\n"

// hookVia is how a post goes where approving's messaging sends it: to
// Slack, by the webhook the file names.
const hookVia = "Slack, by incoming webhook"

// summaryPost is a Summary post an agent asked for over MCP.
func summaryPost() store.PendingWrite {
	return store.PendingWrite{
		Surface: "mcp", Actor: "claude-code", Write: tier.PostActivity, Text: summaryText, Via: hookVia,
	}
}

// approving is a repository on GitHub whose messaging posts to hook, and the
// home its store is kept under.
func approving(t *testing.T, hook *clitest.CapturingWebhook) clitest.Place {
	t.Helper()

	repo := clitest.RepoWithRemote(t, "https://github.com/owner/repo.git")
	clitest.WriteFile(t, clitest.Home(t), `{"messaging":{"webhook_url":"`+hook.URL+`"}}`)

	return clitest.Place{Dir: repo, Home: clitest.Home(t)}
}

// parkedUnder parks write in repo, in the store a run with home keeps, as an
// agent's surface would, and is the write parked.
func parkedUnder(t *testing.T, home, repo string, write store.PendingWrite) store.PendingWrite {
	t.Helper()

	dir, err := clitest.StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	write.Repo, write.ParkedAt = repo, time.Now()

	parked, err := store.New(dir, store.ModeWrites).Park(t.Context(), write)
	if err != nil {
		t.Fatalf("parking %+v: %v", write, err)
	}

	return parked
}

// standing is how the write parked by writeID stands in the store under
// home.
func standing(t *testing.T, home, writeID string) store.Decision {
	t.Helper()

	dir, err := clitest.StoreDir(home)
	if err != nil {
		t.Fatal(err)
	}

	parked, found, err := store.New(dir, store.ModeWrites).Parked(t.Context(), writeID)
	if err != nil || !found {
		t.Fatalf("reading the write parked: %v, found %v", err, found)
	}

	return parked.Decision
}

func TestApproveRefusesWithoutATerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.Scripted(nil, nil), "approve", parked.ID)

	// Assert
	if !errors.Is(err, cmdkit.ErrNoTerminal) || !strings.Contains(err.Error(), "at a terminal") {
		t.Fatalf("approve with no terminal = %v, want it refused, saying to run it at one", err)
	}

	wantExit(t, err, 2)

	if decision := standing(t, place.Home, parked.ID); decision != store.Waiting || len(hook.Posted()) != 0 {
		t.Errorf("the write is %s and %q was posted; want it still waiting, nothing posted", decision, hook.Posted())
	}
}

func TestApproveHasNoYesFlag(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approve", "--yes", parked.ID)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "unknown flag: --yes") {
		t.Fatalf("approve --yes = %v, want --yes refused as no flag of approve's", err)
	}

	wantExit(t, err, 2)
}

func TestApproveRefusesAWriteOfAnotherRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, "github.com/owner/other", summaryPost())

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approve", parked.ID)

	// Assert
	if !errors.Is(err, approval.ErrAnotherRepository) {
		t.Fatalf("approve of another repository's write = %v, want approval.ErrAnotherRepository", err)
	}

	wantExit(t, err, 4)

	if decision := standing(t, place.Home, parked.ID); decision != store.Waiting {
		t.Errorf("the write is %s, want it still waiting for its own repository", decision)
	}
}

func TestApproveShowsTheWholeWriteThenRunsIt(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	var asked []string

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.Answering("y", &asked), "approve", parked.ID)

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, "- merged PROJ-7 Redact tokens in the log") ||
		!strings.Contains(printed.Stdout, "claude-code") {
		t.Fatalf("approve = %v, printed:\n%s\nwant the whole Summary and who asked, shown before it runs", err,
			printed.Stdout)
	}

	if len(asked) != 1 || !strings.Contains(asked[0], "Approve") {
		t.Errorf("asked %q, want the approval asked once", asked)
	}

	if posts := hook.Posted(); len(posts) != 1 || !strings.Contains(posts[0], "merged PROJ-7") {
		t.Errorf("posted %q, want the Summary once", posts)
	}

	if decision := standing(t, place.Home, parked.ID); decision != store.Approved {
		t.Errorf("the write is %s, want it approved", decision)
	}
}

func TestADeclinedApprovalDecidesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	var asked []string

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.Answering("n", &asked), "approve", parked.ID)

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, "still waits") || len(hook.Posted()) != 0 {
		t.Errorf("declined approve = %v, said %q, posted %q; want it said it still waits, nothing posted",
			err, printed.Stderr, hook.Posted())
	}

	if decision := standing(t, place.Home, parked.ID); decision != store.Waiting {
		t.Errorf("the write is %s, want it still waiting", decision)
	}
}

func TestRejectRejectsAtATerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	var asked []string

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.Answering("y", &asked), "reject", parked.ID)

	// Assert
	if err != nil || len(hook.Posted()) != 0 {
		t.Fatalf("reject = %v, posted %q; want it rejected and nothing posted", err, hook.Posted())
	}

	if decision := standing(t, place.Home, parked.ID); decision != store.Rejected {
		t.Errorf("the write is %s, want it rejected", decision)
	}
}

func TestRejectRefusesWithoutATerminal(t *testing.T) {
	t.Parallel()

	// Arrange
	hook := clitest.NewCapturingWebhook(t)
	place := approving(t, hook)
	parked := parkedUnder(t, place.Home, ownerRepo, summaryPost())

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.Scripted(nil, nil), "reject", parked.ID)

	// Assert
	if !errors.Is(err, cmdkit.ErrNoTerminal) || standing(t, place.Home, parked.ID) != store.Waiting {
		t.Errorf("reject with no terminal = %v, want it refused and the write still waiting", err)
	}
}

func TestApproveOfAWriteNoOneParkedIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))

	// Act
	_, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approve", "NOSUCHWRITE")

	// Assert
	if !errors.Is(err, store.ErrNoPendingWrite) {
		t.Fatalf("approve of no write = %v, want store.ErrNoPendingWrite", err)
	}

	wantExit(t, err, 4)
}

func TestApprovalsListsTheWritesWaitingHereWhole(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	here := parkedUnder(t, place.Home, ownerRepo, summaryPost())
	elsewhere := parkedUnder(t, place.Home, "github.com/owner/other", summaryPost())

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approvals")

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, here.ID) || strings.Contains(printed.Stdout, elsewhere.ID) ||
		!strings.Contains(printed.Stdout, "- merged PROJ-7 Redact tokens in the log") {
		t.Errorf("approvals = %v, printed:\n%s\nwant this repository's write alone, its text whole", err, printed.Stdout)
	}
}

func TestApprovalsShowsAPostGoingToTheWebhooksOwnChannelWhateverItNames(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))
	elsewhere := summaryPost()
	elsewhere.Channel = "#elsewhere"
	parkedUnder(t, place.Home, ownerRepo, elsewhere)

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approvals")

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, "the channel its webhook is bound to") ||
		strings.Contains(printed.Stdout, "#elsewhere") {
		t.Errorf("approvals = %v, printed:\n%s\nwant the post shown going to the webhook's own channel", err,
			printed.Stdout)
	}
}

func TestApprovalsShowsAPostGoingToTheChannelItNamesWithAUserToken(t *testing.T) {
	t.Parallel()

	// Arrange
	place := clitest.Place{Dir: clitest.RepoWithRemote(t, "https://github.com/owner/repo.git"), Home: clitest.Home(t)}
	clitest.WriteFile(t, place.Home, `{"messaging":{"kind":"slack","client_id":"1234.5678","channel":"#team"}}`)

	elsewhere := summaryPost()
	elsewhere.Channel = "#elsewhere"
	parkedUnder(t, place.Home, ownerRepo, elsewhere)

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approvals")

	// Assert
	if err != nil || !strings.Contains(printed.Stdout, "posts to #elsewhere") {
		t.Errorf("approvals = %v, printed:\n%s\nwant the post shown going to #elsewhere", err, printed.Stdout)
	}
}

func TestApprovalsSaysWhenNothingWaits(t *testing.T) {
	t.Parallel()

	// Arrange
	place := approving(t, clitest.NewCapturingWebhook(t))

	// Act
	printed, err := clitest.RunStreamsAt(t, place, clitest.UnusedPrompt(t), "approvals")

	// Assert
	if err != nil || printed.Stdout != "" || !strings.Contains(printed.Stderr, "Nothing waits for approval") {
		t.Errorf("approvals = %v, printed %q, said %q; want nothing printed and that nothing waits",
			err, printed.Stdout, printed.Stderr)
	}
}

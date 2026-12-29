// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// The tools that park a write for the person, and the one that says how it
// stands.
const (
	toolAnnounce       = "announcement_post"
	toolSummaryPost    = "summary_post"
	toolMerge          = "pull_request_merge"
	toolApprovalStatus = "approval_status"
	methodArg          = "method"
	parkedRepo         = "github.com/example/repo"
	parkedHead         = "4f1c2e9a"
	summaryMarkdown    = "# 2026-12-28\n\n- merged PROJ-7 Redact tokens\n"
)

// parkingIn is the parking of parkedRepo over kept, as the wiring binds it.
func parkingIn(kept store.Store) seams.Parking {
	return seams.Parking{
		Repo: parkedRepo,
		Park: func(ctx context.Context, write store.PendingWrite) (store.PendingWrite, error) {
			write.Repo, write.ParkedAt = parkedRepo, time.Now()

			return kept.Park(ctx, write)
		},
		Waiting: func(ctx context.Context) ([]store.PendingWrite, error) { return kept.PendingWrites(ctx, time.Now()) },
		Parked:  kept.Parked,
		Decide: func(ctx context.Context, decided store.Approval) (store.PendingWrite, error) {
			decided.At = time.Now()

			return kept.Decide(ctx, decided)
		},
	}
}

// mergeableForge has the branch's pull request open, approved and clean at
// parkedHead, its CI passed, merged by squash alone, recording any merge.
func mergeableForge(merged *[]forge.PullRequest) seams.Forge {
	return seams.Forge{
		FindPullRequest: func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{
				Number: 42, URL: "https://github.com/example/repo/pull/42", Title: "Redact the tokens",
				State: forge.StateOpen, Mergeable: forge.MergeClean, Approvals: 1, HeadCommit: parkedHead,
			}, true, nil
		},
		CheckStatus: func(context.Context, forge.PullRequest, string) (forge.CI, error) {
			return forge.CI{State: forge.CIPassed}, nil
		},
		MergeMethods: func(context.Context) ([]forge.MergeMethod, error) {
			return []forge.MergeMethod{forge.MergeSquash}, nil
		},
		Merge: func(_ context.Context, pull forge.PullRequest, _ forge.MergeMethod) error {
			*merged = append(*merged, pull)

			return nil
		},
		Kind: forge.KindGitHub,
	}
}

// parkingDeps grant local, parking in kept, with messaging set up over a
// webhook to #team, over the working branch and its mergeable pull request.
func parkingDeps(kept store.Store, merged *[]forge.PullRequest) mcpserver.Deps {
	cfg := config.Default()
	cfg.Messaging.WebhookURL, cfg.Messaging.Channel = "https://hooks.slack.com/services/T0/B0/x", "#team"

	return mcpserver.Deps{
		Jira: trackerSeams(), Git: workingGit(), Forge: mergeableForge(merged), Config: cfg, Grant: tier.Local,
		Version: testName, Projects: []string{project}, Parking: parkingIn(kept), Now: time.Now,
	}
}

// parkedAnswer is what a parking tool answers.
type parkedAnswer struct {
	Parked bool   `json:"parked"`
	ID     string `json:"id"`
	Said   string `json:"said"`
	Text   string `json:"text"`
}

// waitingIn is every write waiting in kept.
func waitingIn(t *testing.T, kept store.Store) []store.PendingWrite {
	t.Helper()

	waiting, err := kept.PendingWrites(t.Context(), time.Now())
	if err != nil {
		t.Fatalf("reading the writes waiting: %v", err)
	}

	return waiting
}

func TestTheAnnounceToolParksAndPostsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolAnnounce, map[string]any{})

	// Assert
	answer := structured[parkedAnswer](t, result)
	waiting := waitingIn(t, kept)

	if !answer.Parked || len(waiting) != 1 || waiting[0].ID != answer.ID {
		t.Fatalf("%s = %+v (failure %q), waiting %+v; want the announcement parked", toolAnnounce, answer,
			failure(result), waiting)
	}

	want := store.PendingWrite{
		ID: answer.ID, ParkedAt: waiting[0].ParkedAt, Repo: parkedRepo, Surface: "mcp", Actor: testName,
		Write: tier.Announce, Channel: "", Text: answer.Text, Via: hookVia, Pull: 42,
		Head: parkedHead, Moment: "ready", Decision: store.Waiting,
	}
	if waiting[0] != want || !strings.Contains(answer.Text, "pull/42") {
		t.Errorf("parked %+v, want %+v: #42's announcement to the webhook's channel at its head, whole, "+
			"asked over MCP",
			waiting[0], want)
	}
}

// standup is a channel an agent asks to post to, by the argument channelArg.
const (
	standup    = "#standup"
	channelArg = "channel"
)

// userTokenParkingDeps are parkingDeps posting with a Slack user token, which
// posts to the channel it is asked.
func userTokenParkingDeps(kept store.Store) mcpserver.Deps {
	deps := parkingDeps(kept, &[]forge.PullRequest{})
	deps.Config.Messaging.WebhookURL, deps.Config.Messaging.ClientID = "", "1234.5678"

	return deps
}

func TestAParkingToolRefusesAChannelAWebhookCannotPostTo(t *testing.T) {
	t.Parallel()

	tools := map[string]map[string]any{
		toolAnnounce:    {channelArg: standup},
		toolSummaryPost: {textArg: summaryMarkdown, channelArg: standup},
	}

	for tool, args := range tools {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := store.New(t.TempDir(), store.ModeWrites)
			session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

			// Act
			result := call(t, session, tool, args)

			// Assert
			if waiting := waitingIn(t, kept); !strings.Contains(failure(result), "Slack user token") || len(waiting) != 0 {
				t.Errorf("%s = %q, waiting %+v; want a refusal naming the user token and nothing parked",
					tool, failure(result), waiting)
			}
		})
	}
}

func TestTheSummaryPostToolParksTheWholeText(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	session := serve(t, userTokenParkingDeps(kept))

	// Act
	result := call(t, session, toolSummaryPost, map[string]any{textArg: summaryMarkdown, channelArg: standup})

	// Assert
	waiting := waitingIn(t, kept)
	if answer := structured[parkedAnswer](t, result); !answer.Parked || len(waiting) != 1 ||
		waiting[0].Write != tier.PostActivity || waiting[0].Text != summaryMarkdown ||
		waiting[0].Channel != standup {
		t.Errorf("%s = %+v (failure %q), waiting %+v; want the Summary parked whole, to #standup",
			toolSummaryPost, answer, failure(result), waiting)
	}
}

func TestTheMergeToolParksAtTheHeadItReadAndMergesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	merged := &[]forge.PullRequest{}
	session := serve(t, parkingDeps(kept, merged))

	// Act
	result := call(t, session, toolMerge, map[string]any{methodArg: string(forge.MergeSquash)})

	// Assert
	waiting := waitingIn(t, kept)
	if answer := structured[parkedAnswer](t, result); !answer.Parked || len(*merged) != 0 || len(waiting) != 1 ||
		waiting[0].Write != tier.MergePullRequest || waiting[0].Head != parkedHead ||
		waiting[0].Method != string(forge.MergeSquash) || waiting[0].Pull != 42 {
		t.Errorf("%s = %+v (failure %q), merged %v, waiting %+v; want #42 parked at its head, nothing merged",
			toolMerge, answer, failure(result), *merged, waiting)
	}
}

func TestTheMergeToolRefusesAMethodTheRepositoryDoesNotPermit(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolMerge, map[string]any{methodArg: "rebase"})

	// Assert
	if !strings.Contains(failure(result), "does not permit") || len(waitingIn(t, kept)) != 0 {
		t.Errorf("%s by rebase failed with %q; want it refused, nothing parked", toolMerge, failure(result))
	}
}

func TestTheMergeToolRefusesAPullRequestThatCannotMergeYet(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	deps := parkingDeps(kept, &[]forge.PullRequest{})
	deps.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
		return forge.CI{State: forge.CIRunning}, nil
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolMerge, map[string]any{methodArg: string(forge.MergeSquash)})

	// Assert
	if !strings.Contains(failure(result), "cannot be merged yet") || len(waitingIn(t, kept)) != 0 {
		t.Errorf("%s while CI runs failed with %q; want it refused, nothing parked", toolMerge, failure(result))
	}
}

func TestNothingParksOverMCPWithTheStoreOff(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, parkingDeps(store.New(t.TempDir(), store.ModeOff), &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolAnnounce, map[string]any{})

	// Assert
	if !strings.Contains(failure(result), "only the person") {
		t.Errorf("%s with the store off failed with %q; want it refused as the person's alone",
			toolAnnounce, failure(result))
	}
}

func TestAParkingToolUnderDryRunParksNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	deps := parkingDeps(kept, &[]forge.PullRequest{})
	deps.DryRun = true
	session := serve(t, deps)

	// Act
	result := call(t, session, toolAnnounce, map[string]any{})

	// Assert
	answer := structured[parkedAnswer](t, result)
	if answer.Parked || !strings.HasPrefix(answer.Said, "dry run") || len(waitingIn(t, kept)) != 0 {
		t.Errorf("%s under --dry-run = %+v (failure %q); want it said and nothing parked",
			toolAnnounce, answer, failure(result))
	}
}

func TestApprovalStatusSaysHowAParkedWriteStands(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	session := serve(t, parkingDeps(kept, &[]forge.PullRequest{}))
	parked := structured[parkedAnswer](t, call(t, session, toolAnnounce, map[string]any{}))

	_, err := kept.Decide(t.Context(), store.Approval{ID: parked.ID, Decision: store.Rejected, At: time.Now()})
	if err != nil {
		t.Fatalf("rejecting: %v", err)
	}

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": parked.ID})

	// Assert
	answer := structured[struct {
		Write    string `json:"write"`
		Decision string `json:"decision"`
	}](t, result)
	if answer.Decision != "rejected" || answer.Write != string(tier.Announce) {
		t.Errorf("%s = %+v (failure %q), want the announcement read as rejected",
			toolApprovalStatus, answer, failure(result))
	}
}

func TestApprovalStatusOfNoWriteIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), &[]forge.PullRequest{}))

	// Act
	result := call(t, session, toolApprovalStatus, map[string]any{"id": "NOSUCHWRITE"})

	// Assert
	if !strings.Contains(failure(result), "no write waits") {
		t.Errorf("%s of no write failed with %q, want it refused", toolApprovalStatus, failure(result))
	}
}

func TestASummaryHoldingTextNoOneSeesIsRefusedNotParked(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := userTokenParkingDeps(store.New(t.TempDir(), store.ModeWrites))
	deps.Parking.Park = func(context.Context, store.PendingWrite) (store.PendingWrite, error) {
		return store.PendingWrite{}, seams.ErrUnseenText
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolSummaryPost, map[string]any{textArg: summaryMarkdown + "\u200b"})

	// Assert
	if said := failure(result); !strings.Contains(said, "refused") || !strings.Contains(said, "no one sees") {
		t.Errorf("%s = %q, want it refused, saying the text holds characters no one sees", toolSummaryPost, said)
	}
}

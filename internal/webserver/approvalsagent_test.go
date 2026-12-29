// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// parkedOnceCIPasses asks for the announcement once CI passes as the agent,
// and is the problem it was answered, failing the test unless it was parked.
func parkedOnceCIPasses(t *testing.T, agent http.Handler) api.Problem {
	t.Helper()

	recorder := postAnnounce(t, agent, map[string]string{channelField: slackChannel, whenField: whenCIPasses})

	parked := assertProblem(t, recorder, http.StatusForbidden, "approval")
	if parked.Code != api.ProblemCodeApprovalRequired || parked.Approval == nil {
		t.Fatalf("problem = %+v, want approval_required naming the write parked", parked)
	}

	return parked
}

func TestAnAgentsAnnouncementOnceCIPassesIsParkedNotHeld(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, _ := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	cancelHeld(t, agent)

	// Act
	parked := parkedOnceCIPasses(t, agent)

	// Assert
	if held := heldAnnouncement(t, agent); held != nil || made.count() != 0 {
		t.Errorf("held %+v, posted %q; want nothing held for CI and nothing posted", held, made.posts)
	}

	waiting := parkedOn(t, agent)
	if len(waiting) != 1 || waiting[0].ID != *parked.Approval || !waiting[0].WhenCiPasses {
		t.Errorf("waiting = %+v, want the announcement parked as asked for once CI passes", waiting)
	}
}

func TestAnAnnouncementOnceCIPassesIsNotApprovedWhileCIRuns(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), made)
	deps.Forge.CheckStatus = func(context.Context, forge.PullRequest, string) (forge.CI, error) {
		return forge.CI{State: forge.CIRunning, Total: 3, Done: 1}, nil
	}
	agent, sessions := servedTo(t, deps)
	owner := asOwner(t, agent, sessions)
	parkedOnceCIPasses(t, agent)
	shown := parkedOn(t, owner)[0]

	// Act
	answered := approve(t, owner, shown)

	// Assert
	if answered != http.StatusConflict || made.count() != 0 {
		t.Errorf("approval = %d, posted %q; want 409 and nothing posted while CI runs", answered, made.posts)
	}

	if waiting := parkedOn(t, owner); len(waiting) != 1 {
		t.Errorf("waiting = %+v, want it still waiting, its approval unspent", waiting)
	}
}

func TestAnAgentSessionGrantedReadParksNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, sessions := webtest.ServeAgent(t, agentWorld(parkingDeps(store.New(t.TempDir(), store.ModeWrites), made)),
		edge.Grant{Name: "reader", Tier: tier.Read, Life: agentLife})

	// Act
	recorder := postAnnounce(t, agent, map[string]string{channelField: slackChannel})

	// Assert
	refused := assertProblem(t, recorder, http.StatusForbidden, "granted writes up to read")
	if refused.Code != api.ProblemCodeNotGranted || made.count() != 0 {
		t.Errorf("problem = %+v, posted %q; want not_granted and nothing posted", refused, made.posts)
	}

	if waiting := parkedOn(t, asOwner(t, agent, sessions)); len(waiting) != 0 {
		t.Errorf("waiting = %+v, want nothing parked", waiting)
	}
}

func TestAWriteParkedInAnotherRepositoryIsNotShownHere(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)

	elsewhere, err := kept.Park(t.Context(), store.PendingWrite{
		ParkedAt: time.Now(), Repo: "github.com/example/other", Surface: "web", Actor: "agent session other",
		Write: tier.PostActivity, Channel: "#other", Text: "Only the other repository's to read.",
	})
	if err != nil {
		t.Fatalf("parking elsewhere: %v", err)
	}

	agent, _ := servedTo(t, parkingDeps(kept, &sent{}))

	// Act
	recorder := webtest.Get(t, agent, approvalsAt+"/"+elsewhere.ID)

	// Assert
	assertProblem(t, recorder, http.StatusNotFound, "no write waits")
}

func TestAWriteLeftPastItsHourReadsExpired(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)

	stale, err := kept.Park(t.Context(), store.PendingWrite{
		ParkedAt: time.Now().Add(-2 * store.ApprovalLife), Repo: parkedRepo, Surface: "web",
		Actor: "agent session reviewer", Write: tier.PostActivity, Channel: "#team", Text: "Late.",
	})
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	agent, _ := servedTo(t, parkingDeps(kept, &sent{}))

	// Act
	recorder := webtest.Get(t, agent, approvalsAt+"/"+stale.ID)

	// Assert
	read := webtest.Decode[api.PendingApproval](t, recorder)
	if recorder.Code != http.StatusOK || read.Decision != api.PendingApprovalDecisionExpired {
		t.Errorf("GET = %d %+v, want it read as expired", recorder.Code, read)
	}
}

func TestAnAgentsSummaryTooLongIsRefusedBeforeItParks(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	world := agentWorld(parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	world.Config.Messaging = config.Messaging{
		Kind: config.KindDiscord, WebhookURL: "https://discord.example/api/webhooks/2/y",
	}
	agent, sessions := webtest.ServeAgent(t, world, edge.Grant{Name: "reviewer", Tier: tier.Notify, Life: agentLife})
	fields := tuesdaysSummary()
	fields[textField] = "# " + tuesday + "\n\n- " + strings.Repeat("x", 2500) + "\n"

	// Act
	recorder := postActivity(t, agent, fields)

	// Assert
	refused := assertProblem(t, recorder, http.StatusUnprocessableEntity, "too long for Discord")
	if refused.Code != api.ProblemCodeTooLong || made.count() != 0 {
		t.Errorf("problem = %+v, posted %q; want too_long and nothing posted", refused, made.posts)
	}

	if waiting := parkedOn(t, asOwner(t, agent, sessions)); len(waiting) != 0 {
		t.Errorf("waiting = %+v, want nothing parked", waiting)
	}
}

// approved approves the write shown as handler, sending its digest, failing
// the test unless it was approved, and is the write as answered.
func approved(t *testing.T, handler http.Handler, shown api.PendingApproval) api.PendingApproval {
	t.Helper()

	recorder := webtest.Send(t, handler, http.MethodPost, approvalsAt+"/"+shown.ID+"/approve",
		`{"digest":"`+shown.Digest+`"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("approving = %d: %s, want 200", recorder.Code, recorder.Body.String())
	}

	return webtest.Decode[api.PendingApproval](t, recorder)
}

func TestAnApprovedAnnouncementTheStoreCouldNotConfirmCarriesAWarning(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	memory := &announceMemory{confirmErr: errStoreFull}
	agent, sessions := servedTo(t, memory.bind(parkingDeps(store.New(t.TempDir(), store.ModeWrites), made)))
	owner := asOwner(t, agent, sessions)
	parkedBy(t, agent)
	shown := parkedOn(t, owner)[0]

	// Act
	answer := approved(t, owner, shown)

	// Assert
	if made.count() != 1 || answer.Warning == nil || *answer.Warning != unconfirmed {
		t.Errorf("approval = %+v after %d posts, want it posted once and warned %q", answer, made.count(), unconfirmed)
	}
}

func TestAnApprovedAnnouncementTheStoreConfirmedCarriesNoWarning(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	memory := &announceMemory{}
	agent, sessions := servedTo(t, memory.bind(parkingDeps(store.New(t.TempDir(), store.ModeWrites), made)))
	owner := asOwner(t, agent, sessions)
	parkedBy(t, agent)
	shown := parkedOn(t, owner)[0]

	// Act
	answer := approved(t, owner, shown)

	// Assert
	if made.count() != 1 || answer.Warning != nil {
		t.Errorf("approval = %+v after %d posts, want it posted once with no warning", answer, made.count())
	}
}

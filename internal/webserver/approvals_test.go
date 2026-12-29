// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// approvalsAt is where the writes waiting are listed, and parkedRepo the
// repository the server parks them in.
const (
	approvalsAt = "/api/approvals"
	parkedRepo  = "github.com/example/repo"
)

// sent is what the fake messaging service and forge were asked to do.
type sent struct {
	lock   sync.Mutex
	posts  []string
	merges []forge.PullRequest
}

// count is how many posts and merges were made.
func (s *sent) count() int {
	s.lock.Lock()
	defer s.lock.Unlock()

	return len(s.posts) + len(s.merges)
}

// parkingOver is the parking of parkedRepo over kept, as the wiring binds it.
func parkingOver(kept store.Store) seams.Parking {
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

// parkingDeps is webtest.FilledDeps parking in kept, its posts and merges
// recorded in made, and #42 approved, so it can be merged, and read again at
// the head it was found at.
func parkingDeps(kept store.Store, made *sent) webserver.Deps {
	deps := webtest.FilledDeps()
	deps.Store.Parking = parkingOver(kept)
	deps.Messaging.Post = func(_ context.Context, channel, text string) error {
		made.lock.Lock()
		defer made.lock.Unlock()

		made.posts = append(made.posts, channel+": "+text)

		return nil
	}
	found := deps.Forge.FindPullRequest
	deps.Forge.FindPullRequest = func(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
		pull, open, err := found(ctx, branch)
		pull.Approvals = 1

		return pull, open, err
	}
	deps.Forge.ReadPullRequest = func(ctx context.Context, _ int) (forge.PullRequest, error) {
		pull, _, err := deps.Forge.FindPullRequest(ctx, "")

		return pull, err
	}
	deps.Forge.MergeMethods = func(context.Context) ([]forge.MergeMethod, error) {
		return []forge.MergeMethod{forge.MergeSquash}, nil
	}
	deps.Forge.Merge = func(_ context.Context, pull forge.PullRequest, _ forge.MergeMethod) error {
		made.lock.Lock()
		defer made.lock.Unlock()

		made.merges = append(made.merges, pull)

		return nil
	}

	return deps
}

// servedTo is the server over deps, presenting a notify agent session, and
// the sessions, whose owner approves.
func servedTo(t *testing.T, deps webserver.Deps) (http.Handler, *edge.Sessions) {
	t.Helper()

	return webtest.ServeAgent(t, agentWorld(deps), edge.Grant{Name: "reviewer", Tier: tier.Notify, Life: agentLife})
}

// asOwner is handler presenting the owner's session in place of the agent's.
func asOwner(t *testing.T, handler http.Handler, sessions *edge.Sessions) http.Handler {
	t.Helper()

	return webtest.PresentingToken(webtest.SessionToken(t, sessions.Owner()), handler)
}

// parkedBy asks for the announcement as the agent, and is the problem it
// was answered, failing the test unless it was parked.
func parkedBy(t *testing.T, agent http.Handler) api.Problem {
	t.Helper()

	recorder := postAnnounce(t, agent, map[string]string{channelField: slackChannel})

	parked := assertProblem(t, recorder, http.StatusForbidden, "approval")
	if parked.Code != api.ProblemCodeApprovalRequired || parked.Approval == nil || *parked.Approval == "" {
		t.Fatalf("problem = %+v, want approval_required naming the write parked", parked)
	}

	return parked
}

// parkedOn is the writes waiting, as handler lists them.
func parkedOn(t *testing.T, handler http.Handler) []api.PendingApproval {
	t.Helper()

	recorder := webtest.Get(t, handler, approvalsAt)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", approvalsAt, recorder.Code, recorder.Body.String())
	}

	return webtest.Decode[api.Approvals](t, recorder).Approvals
}

// approve approves the write shown as handler, sending its digest, and is
// the status it was answered.
func approve(t *testing.T, handler http.Handler, shown api.PendingApproval) int {
	t.Helper()

	recorder := webtest.Send(t, handler, http.MethodPost, approvalsAt+"/"+shown.ID+"/approve",
		`{"digest":"`+shown.Digest+`"}`)

	return recorder.Code
}

func TestAnAgentParksAnAnnouncementAndNothingPosts(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, _ := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))

	// Act
	parked := parkedBy(t, agent)

	// Assert
	if made.count() != 0 {
		t.Errorf("posted %q, want nothing posted while the announcement waits", made.posts)
	}

	waiting := parkedOn(t, agent)
	if len(waiting) != 1 || waiting[0].ID != *parked.Approval || waiting[0].Write != api.PendingApprovalWriteAnnounce {
		t.Fatalf("waiting = %+v, want the announcement parked as %s", waiting, *parked.Approval)
	}

	if shown := waiting[0]; shown.Destination != slackChannel || !strings.Contains(shown.Text, "https://x/42") ||
		shown.Actor != "agent session reviewer" || shown.Head != webtest.FilledHead {
		t.Errorf("waiting = %+v, want the whole text, its channel, who asked and the head shown", shown)
	}
}

func TestAnAgentSessionCannotApprove(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, _ := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	parkedBy(t, agent)
	shown := parkedOn(t, agent)[0]

	// Act
	answered := approve(t, agent, shown)

	// Assert
	if answered != http.StatusForbidden || made.count() != 0 {
		t.Errorf("an agent's approval = %d, posted %q; want 403 and nothing posted", answered, made.posts)
	}
}

func TestTheOwnerApprovesAndItPostsOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	owner := asOwner(t, agent, sessions)
	parkedBy(t, agent)
	shown := parkedOn(t, owner)[0]

	// Act
	first := approve(t, owner, shown)
	second := approve(t, owner, shown)

	// Assert
	if first != http.StatusOK || second != http.StatusConflict {
		t.Errorf("approvals = %d, then %d; want 200, then 409", first, second)
	}

	if len(made.posts) != 1 || made.posts[0] != slackChannel+": "+shown.Text {
		t.Errorf("posted %q, want %q once", made.posts, slackChannel+": "+shown.Text)
	}
}

func TestTheOwnerRejectsAndNothingPosts(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	owner := asOwner(t, agent, sessions)
	parkedBy(t, agent)
	shown := parkedOn(t, owner)[0]

	// Act
	recorder := webtest.Send(t, owner, http.MethodPost, approvalsAt+"/"+shown.ID+"/reject", "")

	// Assert
	rejected := webtest.Decode[api.PendingApproval](t, recorder)
	if recorder.Code != http.StatusOK || rejected.Decision != api.PendingApprovalDecisionRejected || made.count() != 0 {
		t.Errorf("reject = %d %+v, posted %q; want it rejected and nothing posted", recorder.Code, rejected, made.posts)
	}

	if waiting := parkedOn(t, owner); len(waiting) != 0 {
		t.Errorf("waiting = %+v, want none once it is rejected", waiting)
	}
}

func TestAnApprovalOfWhatWasNotShownIsAConflict(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	owner := asOwner(t, agent, sessions)
	parkedBy(t, agent)
	shown := parkedOn(t, owner)[0]
	shown.Digest = "0123456789abcdef"

	// Act
	answered := approve(t, owner, shown)

	// Assert
	if answered != http.StatusConflict || made.count() != 0 {
		t.Errorf("approval = %d, posted %q; want 409 and nothing posted", answered, made.posts)
	}
}

func TestNothingParksWithTheStoreOff(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, _ := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeOff), made))

	// Act
	recorder := postAnnounce(t, agent, map[string]string{channelField: slackChannel})

	// Assert
	refused := assertProblem(t, recorder, http.StatusForbidden, "only the owner")
	if refused.Code != api.ProblemCodeNotGranted || made.count() != 0 {
		t.Errorf("problem = %+v, posted %q; want not_granted and nothing posted", refused, made.posts)
	}
}

func TestAnAgentParksASummaryPost(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, _ := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))
	fields := tuesdaysSummary()
	fields[channelField] = teamChannel

	// Act
	recorder := postActivity(t, agent, fields)

	// Assert
	parked := assertProblem(t, recorder, http.StatusForbidden, "approval")
	waiting := parkedOn(t, agent)

	if parked.Code != api.ProblemCodeApprovalRequired || made.count() != 0 || len(waiting) != 1 ||
		waiting[0].Text != summaryMarkdown || waiting[0].Destination != teamChannel {
		t.Errorf("problem %+v, waiting %+v, posted %q; want the Summary parked whole, nothing posted",
			parked, waiting, made.posts)
	}
}

func TestAnAgentParksAMergeAtTheHeadItRead(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))

	// Act
	recorder := webtest.Send(t, agent, http.MethodPost, mergeAt, bySquash)

	// Assert
	parked := assertProblem(t, recorder, http.StatusForbidden, "approval")
	waiting := parkedOn(t, agent)

	if parked.Code != api.ProblemCodeApprovalRequired || made.count() != 0 || len(waiting) != 1 ||
		waiting[0].Head != webtest.FilledHead || waiting[0].Method != string(forge.MergeSquash) || waiting[0].Pull != 42 {
		t.Fatalf("problem %+v, waiting %+v, merged %v; want #42 parked at its head, nothing merged",
			parked, waiting, made.merges)
	}

	approved := approve(t, asOwner(t, agent, sessions), waiting[0])
	if approved != http.StatusOK || len(made.merges) != 1 || made.merges[0].HeadCommit != webtest.FilledHead {
		t.Errorf("approval = %d, merged %+v; want #42 merged once at the head shown", approved, made.merges)
	}
}

func TestAnApprovalOfAWriteNoOneParkedIsNotFound(t *testing.T) {
	t.Parallel()

	// Arrange
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{}))

	// Act
	recorder := webtest.Get(t, asOwner(t, agent, sessions), approvalsAt+"/no-such-id")

	// Assert
	assertProblem(t, recorder, http.StatusNotFound, "no write waits")
}

func TestTheParkedWriteReadsAsDecided(t *testing.T) {
	t.Parallel()

	// Arrange
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{}))
	parked := parkedBy(t, agent)
	approve(t, asOwner(t, agent, sessions), parkedOn(t, agent)[0])

	// Act
	recorder := webtest.Get(t, agent, approvalsAt+"/"+*parked.Approval)

	// Assert
	read := webtest.Decode[api.PendingApproval](t, recorder)
	if recorder.Code != http.StatusOK || read.Decision != api.PendingApprovalDecisionApproved || read.DecidedAt == nil {
		t.Errorf("GET = %d %+v, want it read as approved", recorder.Code, read)
	}
}

func TestTheOwnersAnnouncementIsPostedNotParked(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), made))

	// Act
	recorder := postAnnounce(t, asOwner(t, agent, sessions), map[string]string{channelField: slackChannel})

	// Assert
	if recorder.Code != http.StatusOK || len(made.posts) != 1 {
		t.Errorf("the owner's announcement = %d, posted %q; want it posted at once", recorder.Code, made.posts)
	}
}

func TestAParkedPostShowsAWebhooksOwnChannelWhateverItNames(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)

	_, err := parkingOver(kept).Park(t.Context(), store.PendingWrite{
		Write: tier.PostActivity, Surface: "mcp", Actor: "claude", Channel: "#elsewhere", Text: summaryMarkdown,
	})
	if err != nil {
		t.Fatalf("parking: %v", err)
	}

	handler := webtest.Serve(t, parkingDeps(kept, &sent{}), teamsWebhook())

	// Act
	waiting := parkedOn(t, handler)

	// Assert
	if len(waiting) != 1 || waiting[0].Destination != "the channel its webhook is bound to" {
		t.Errorf("waiting %+v, want the post shown going to the webhook's own channel", waiting)
	}
}

func TestAnAgentsSummaryHoldingTextNoOneSeesIsRefusedNotParked(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{})
	deps.Store.Parking.Park = func(context.Context, store.PendingWrite) (store.PendingWrite, error) {
		return store.PendingWrite{}, seams.ErrUnseenText
	}
	agent, _ := servedTo(t, deps)
	fields := tuesdaysSummary()
	fields[textField] = summaryMarkdown + "\u200b"

	// Act
	recorder := postActivity(t, agent, fields)

	// Assert
	refused := assertProblem(t, recorder, http.StatusUnprocessableEntity, "no one sees")
	if refused.Code != api.ProblemCodeUnprocessable {
		t.Errorf("problem = %+v, want unprocessable", refused)
	}
}

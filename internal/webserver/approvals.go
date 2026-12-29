// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/approval"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// agentAsking is the agent session the request ctx carries, if one does:
// the boundary admits an agent session's announcement, Summary post or
// merge, which no grant reaches, only for the server to park it for the
// owner, so a handler of one parks it where this answers true and makes it
// only for the owner.
func agentAsking(ctx context.Context) (edge.AgentSession, bool) {
	return edge.CallerOf(ctx).Agent()
}

// park parks write, which an agent session asked for here, for the owner to
// approve, and is the problem the agent is told: approval_required naming
// it, or not_granted where the store keeps nothing for it to wait in. A post
// is parked with the way messaging posts now, which it is approved only by.
func (s *server) park(ctx context.Context, write store.PendingWrite) api.Problem {
	write.Surface, write.Actor = string(seams.OnWeb), actorOf(edge.CallerOf(ctx))
	if write.Write != tier.MergePullRequest {
		write.Via = approval.Via(s.config().Messaging)
	}

	parkIt := s.deps.Store.Parking.Park
	if parkIt == nil {
		return nothingParks(write.Write)
	}

	parked, err := parkIt(ctx, write)
	if errors.Is(err, store.ErrNothingParks) {
		return nothingParks(write.Write)
	}

	if errors.Is(err, seams.ErrUnseenText) {
		return problem.New(api.ProblemCodeUnprocessable, err.Error())
	}

	if err != nil {
		return s.fault(err)
	}

	waiting := problem.New(api.ProblemCodeApprovalRequired, fmt.Sprintf(
		"%s waits for its owner's approval as %s, for an hour, and nothing was done yet; "+
			"GET /api/approvals/%s says what became of it", write.Write, parked.ID, parked.ID))
	waiting.Approval = &parked.ID

	return waiting
}

// parkedAs is the answer an operation gives the write park answered parked
// for: its 403, refused, where the write was parked or refused parking, and
// the fault, failed, at its own status where parking failed, so an answer's
// status is always its problem's.
func parkedAs[Answer any](parked api.Problem, refused, failed func(api.Problem) Answer) Answer {
	if parked.Status == http.StatusForbidden {
		return refused(parked)
	}

	return failed(parked)
}

// nothingParks is the refusal of the agent's write named write where the
// store keeps nothing for it to wait for approval in.
func nothingParks(write tier.Write) api.Problem {
	return problem.New(api.ProblemCodeNotGranted, string(write)+" is a write only the owner makes, "+
		"and the store keeps nothing here for an agent's to wait for approval in")
}

// parkedAnnouncement is the announcement delivery would post, as it is
// parked: its whole text, tags and all, where it goes, the pull request, the
// head its CI is read at, its moment, and whether it was asked for once CI
// passes.
func parkedAnnouncement(delivery loop.Delivery, whenCIPasses bool) store.PendingWrite {
	return store.PendingWrite{
		Write: tier.Announce, Channel: delivery.Channel, Text: delivery.TextWithTags(),
		Pull: delivery.Pull.Number, Head: delivery.Head, Moment: approval.MomentName(delivery.Moment),
		WhenCIPasses: whenCIPasses,
	}
}

// parkedMerge is the merge of pull by method, as it is parked: at the head
// it was read at.
func parkedMerge(pull forge.PullRequest, method forge.MergeMethod) store.PendingWrite {
	return store.PendingWrite{
		Write: tier.MergePullRequest, Pull: pull.Number, Head: pull.HeadCommit, Method: string(method),
	}
}

// ListApprovals lists the writes parked in this repository that wait for
// approval, the oldest first; none where the store is not reached.
func (s *server) ListApprovals(
	ctx context.Context, _ api.ListApprovalsRequestObject,
) (api.ListApprovalsResponseObject, error) {
	waiting, err := s.waitingApprovals(ctx)
	if err != nil {
		return problem.Answer[api.ListApprovalsdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	listed := make([]api.PendingApproval, 0, len(waiting))
	for _, write := range waiting {
		listed = append(listed, s.approvalDTO(write))
	}

	return api.ListApprovals200JSONResponse{Approvals: listed}, nil
}

// waitingApprovals is the writes waiting here, none where the store is not
// reached.
func (s *server) waitingApprovals(ctx context.Context) ([]store.PendingWrite, error) {
	if s.deps.Store.Parking.Waiting == nil {
		return nil, nil
	}

	waiting, err := s.deps.Store.Parking.Waiting(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the writes waiting for approval: %w", err)
	}

	return waiting, nil
}

// approvalsWaiting is how many writes wait here, for the frame: none where
// they cannot be read, which the Approvals list then says.
func (s *server) approvalsWaiting(ctx context.Context) int {
	waiting, _ := s.waitingApprovals(ctx)

	return len(waiting)
}

// GetApproval is the write parked by the id in this repository, however it
// stands: one parked in another is not found here, so an agent session
// reads only the writes of the repository it is served.
func (s *server) GetApproval(
	ctx context.Context, request api.GetApprovalRequestObject,
) (api.GetApprovalResponseObject, error) {
	read := s.deps.Store.Parking.Parked
	if read == nil {
		return api.GetApproval404ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeNotFound, store.ErrNoPendingWrite.Error())), nil
	}

	parked, found, err := read(ctx, request.ID)
	if err != nil {
		return problem.Answer[api.GetApprovaldefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	if !found || parked.Repo != s.deps.Store.Parking.Repo {
		return api.GetApproval404ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeNotFound, store.ErrNoPendingWrite.Error())), nil
	}

	return api.GetApproval200JSONResponse(s.approvalDTO(parked)), nil
}

// ApproveWrite approves the write parked by the id, as the digest says the
// page showed it, and runs it here, once, warning of an announcement that
// went out whose claim the store could not confirm. A merge approved drops
// what the server held of the forge, whether the forge took it or not.
func (s *server) ApproveWrite(
	ctx context.Context, request api.ApproveWriteRequestObject,
) (api.ApproveWriteResponseObject, error) {
	decided, err := approval.Approve(ctx, s.deps.Store.Parking, s.approvalRunners(),
		approval.Shown{ID: request.ID, Digest: request.Body.Digest})

	if decided.Write.Write == tier.MergePullRequest {
		s.forgeAnswer.drop()
	}

	if err != nil {
		return problem.Answer[api.ApproveWritedefaultApplicationProblemPlusJSONResponse](s.decisionRefusal(err)), nil
	}

	answer := s.approvalDTO(decided.Write)

	if decided.Unconfirmed != nil {
		// Why the store could not goes to the log alone, as an announcement
		// of the owner's own: its error can name the file.
		s.unexpected(decided.Unconfirmed)

		answer.Warning = report.Optional(loop.UnconfirmedWarning)
	}

	return api.ApproveWrite200JSONResponse(answer), nil
}

// RejectWrite rejects the write parked by the id: nothing runs.
func (s *server) RejectWrite(
	ctx context.Context, request api.RejectWriteRequestObject,
) (api.RejectWriteResponseObject, error) {
	decided, err := approval.Reject(ctx, s.deps.Store.Parking, request.ID)
	if err != nil {
		return problem.Answer[api.RejectWritedefaultApplicationProblemPlusJSONResponse](s.decisionRefusal(err)), nil
	}

	return api.RejectWrite200JSONResponse(s.approvalDTO(decided)), nil
}

// approvalRunners are what an approved write runs through here: the
// forge, the post, the store's claims, the service a Summary is rendered
// for and how messaging posts now, as the owner's own write would.
func (s *server) approvalRunners() approval.Runners {
	settings := s.config().Messaging

	return approval.Runners{
		Forge: s.deps.Forge, Post: s.deps.Messaging.Post, Memory: s.announceMemory(loop.AnnounceMemory{}),
		Kind: settings.Kind, Via: approval.Via(settings),
	}
}

// decisionClass is the problem code a decision refused for one of causes
// is told with, in the cause's own words.
type decisionClass struct {
	causes []error
	code   api.ProblemCode
}

// decisionRefusal is the problem a decision that failed with err is told:
// a write no one parked is not found; one decided already, past its hour,
// changed since it was shown, parked in another repository, parked to post
// another way than messaging posts now, or waiting for CI that has not
// passed a conflict; one that cannot wait or run here unprocessable; and an
// approved write that failed as the write's own operation would tell it.
func (s *server) decisionRefusal(err error) api.Problem {
	classes := []decisionClass{
		{causes: []error{store.ErrNoPendingWrite}, code: api.ProblemCodeNotFound},
		{
			causes: []error{
				store.ErrDecidedAlready, store.ErrApprovalExpired, store.ErrApprovalChanged,
				approval.ErrAnotherRepository, approval.ErrMessagingChanged, approval.ErrCINotPassed,
			},
			code: api.ProblemCodeConflict,
		},
		{
			causes: []error{
				store.ErrNothingParks, approval.ErrParkingUnavailable, approval.ErrNotParkable,
				approval.ErrCannotRunHere,
			},
			code: api.ProblemCodeUnprocessable,
		},
		{causes: []error{loop.ErrCIFailed}, code: api.ProblemCodeCiFailed},
	}

	for _, class := range classes {
		for _, cause := range class.causes {
			if errors.Is(err, cause) {
				return problem.New(class.code, cause.Error())
			}
		}
	}

	return s.refusal(err)
}

// approvalDTO is write as the page shows it: everything it would do, where
// a post goes in words as messaging sends it, how it stands now, and the
// digest an approval sends back.
func (s *server) approvalDTO(write store.PendingWrite) api.PendingApproval {
	shown := api.PendingApproval{
		ID: write.ID, Write: api.PendingApprovalWrite(write.Write), Surface: api.PendingApprovalSurface(write.Surface),
		Actor: write.Actor, ParkedAt: write.ParkedAt, ExpiresAt: write.Expires(),
		Destination: "", Channel: write.Channel, Text: write.Text, Pull: write.Pull, Head: write.Head,
		Moment: write.Moment, WhenCiPasses: write.WhenCIPasses, Method: write.Method,
		Decision: api.PendingApprovalDecision(write.StandsAt(s.now())), DecidedAt: nil, Digest: write.Digest(),
	}

	if write.Write != tier.MergePullRequest {
		shown.Destination = destination(write.Channel, s.config().Messaging)
	}

	if !write.DecidedAt.IsZero() {
		shown.DecidedAt = &write.DecidedAt
	}

	return shown
}

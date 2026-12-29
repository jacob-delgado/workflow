// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/armed"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// Why a write to the branch's pull request was not made.
var (
	errReviewWriteUnavailable = errors.New("that is not available here")
	errNoOpenPull             = errors.New("the branch has no open pull request")
	errNotMergeable           = errors.New("it cannot be merged yet: it must be open, ready for review, " +
		"free of conflicts, approved with no changes asked for, and its CI passed, " +
		"or no check reported on its head for " + minutes(armed.NoCIPatience))
	errNotFinishable  = errors.New("this branch cannot be finished")
	errNothingToRerun = errors.New("there is nothing to re-run: only failed CI on an open pull request is")
	errNoMergeMethod  = errors.New("the repository permits no merge method")
	errTitleRequired  = errors.New("a title is required")
)

// pullRead is the checked-out branch, its pull request, whether there is
// one, and its CI, each read afresh, so a write goes only where the forge
// says it can now — never on what a frame showed an interval ago.
type pullRead struct {
	branch gitrepo.Branch
	pull   forge.PullRequest
	found  bool
	ci     forge.CI
}

// readPull reads the branch and its pull request afresh, and its CI when asked
// and there is a seam to read it with.
func (s *server) readPull(ctx context.Context, withCI bool) (pullRead, error) {
	if s.deps.Git.Branch == nil || s.deps.Forge.FindPullRequest == nil {
		return pullRead{}, nil
	}

	branch, err := s.deps.Git.Branch(ctx)
	if err != nil {
		return pullRead{}, err
	}

	pull, found, err := s.deps.Forge.FindPullRequest(ctx, branch.Name)
	if err != nil {
		return pullRead{}, err
	}

	read := pullRead{branch: branch, pull: pull, found: found}
	if withCI && found && s.deps.Forge.CheckStatus != nil {
		read.ci, err = s.deps.Forge.CheckStatus(ctx, pull, branch.Head)
	}

	return read, err
}

// refusal is the problem a review write is refused with: a conflict for what
// the pull request is not ready for, a 422 for what is not available or not
// permitted, and anything else — a read or a write that failed — classified
// by fault, which tells a token turned down in the forge's words.
func (s *server) refusal(err error) api.Problem {
	switch {
	case errors.Is(err, errNoOpenPull), errors.Is(err, errNotFinishable), errors.Is(err, errNothingToRerun):
		return problem.New(api.ProblemCodeConflict, err.Error())
	case errors.Is(err, errFinishRefused):
		return problem.New(api.ProblemCodeUnprocessable, "git would not finish the branch; "+
			"finish it with F in the terminal's Review pane to see git's reason")
	case errors.Is(err, errNotMergeable):
		return problem.New(api.ProblemCodeConflict, "the "+s.noun()+" "+err.Error())
	case errors.Is(err, errReviewWriteUnavailable), errors.Is(err, errNoMergeMethod),
		errors.Is(err, errTitleRequired), errors.Is(err, errMethodNotPermitted):
		return problem.New(api.ProblemCodeUnprocessable, err.Error())
	default:
		return s.fault(err)
	}
}

// branchOpenPull is the branch's open pull request, read afresh, or errNoOpenPull.
func (s *server) branchOpenPull(ctx context.Context) (forge.PullRequest, error) {
	read, err := s.readPull(ctx, false)
	if err != nil {
		return forge.PullRequest{}, err
	}

	if !read.found || !read.pull.IsOpen() {
		return forge.PullRequest{}, errNoOpenPull
	}

	return read.pull, nil
}

// GetPullRequestText reads the branch's open pull request's title and
// description afresh, for the editor the terminal's e opens.
func (s *server) GetPullRequestText(
	ctx context.Context, _ api.GetPullRequestTextRequestObject,
) (api.GetPullRequestTextResponseObject, error) {
	pull, err := s.branchOpenPull(ctx)
	if err != nil {
		return problem.Answer[api.GetPullRequestTextdefaultApplicationProblemPlusJSONResponse](s.refusal(err)), nil
	}

	return api.GetPullRequestText200JSONResponse(api.PullRequestText{Title: pull.Title, Body: pull.Body}), nil
}

// EditPullRequest saves a new title and description on the branch's open pull
// request, as the terminal's editor does.
func (s *server) EditPullRequest(
	ctx context.Context, request api.EditPullRequestRequestObject,
) (api.EditPullRequestResponseObject, error) {
	edited, err := s.editPull(ctx, forge.PullRequestEdit{Title: request.Body.Title, Body: request.Body.Body})
	if err != nil {
		return problem.Answer[api.EditPullRequestdefaultApplicationProblemPlusJSONResponse](s.refusal(err)), nil
	}

	return api.EditPullRequest200JSONResponse(report.Pull(edited)), nil
}

// editPull checks the edit and makes it on the branch's open pull request.
func (s *server) editPull(ctx context.Context, edit forge.PullRequestEdit) (forge.PullRequest, error) {
	if s.deps.Forge.EditPullRequest == nil {
		return forge.PullRequest{}, errReviewWriteUnavailable
	}

	if strings.TrimSpace(edit.Title) == "" {
		return forge.PullRequest{}, errTitleRequired
	}

	pull, err := s.branchOpenPull(ctx)
	if err != nil {
		return forge.PullRequest{}, err
	}

	edited, err := s.deps.Forge.EditPullRequest(ctx, pull, edit)
	if err != nil {
		return forge.PullRequest{}, err
	}

	s.forgeAnswer.drop()

	return edited, nil
}

// errMethodNotPermitted refuses a merge by a method the repository does not
// permit.
var errMethodNotPermitted = errors.New("the repository does not permit merging by that method")

// mergeablePull is the branch's pull request, read afresh with its CI, when it
// can be merged by armed.HeadWatch's CanMerge over the server's reads — the
// terminal's own rule — or errNotMergeable. A read that fails counts no quiet
// across it.
func (s *server) mergeablePull(ctx context.Context) (forge.PullRequest, error) {
	if s.deps.Forge.Merge == nil || s.deps.Forge.MergeMethods == nil {
		return forge.PullRequest{}, errReviewWriteUnavailable
	}

	ask := s.quiet.ask()

	read, err := s.readPull(ctx, true)
	if err != nil {
		s.quiet.unheard(ask)

		return forge.PullRequest{}, err
	}

	// CI it cannot read is the zero CI, which reports none, as a repository
	// with no CI does: CanMerge would take one for the other.
	if !read.found || s.deps.Forge.CheckStatus == nil {
		return forge.PullRequest{}, errNotMergeable
	}

	if !s.quiet.heard(ask, read.pull, read.ci, s.now()).CanMerge(read.pull, read.ci) {
		return forge.PullRequest{}, errNotMergeable
	}

	return read.pull, nil
}

// headQuiet is an armed.HeadWatch the server's reads of CI add to, however
// many requests read at once. Each read takes an ask as it begins, before its
// pull request is found, since the watch is keyed on the head that find
// answers; the watch takes in a read only when it was asked after the last
// read it took in. So a read of the head before a push that answers after a
// read of the head after it does not set the watch back to the old head, which
// would start the new head's quiet again from nothing. A read is heard when it
// is newer than the last heard, not only when it is the last asked, as
// armed.Hold hears: many requests read at once here, and hearing only the last
// asked would drop every read another overlapped.
type headQuiet struct {
	mu    sync.Mutex
	watch armed.HeadWatch
	// asked numbers each read as it begins; took is the ask of the last read
	// the watch took in.
	asked, took round
}

// ask numbers a read of CI as it begins, for heard or unheard to name it by.
func (q *headQuiet) ask() round {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.asked = q.asked.next()

	return q.asked
}

// heard adds the read asked as ask, of pull's CI heard at readAt, which
// reported run, and answers the watch it leaves.
func (q *headQuiet) heard(ask round, pull forge.PullRequest, run forge.CI, readAt time.Time) armed.HeadWatch {
	return q.hear(ask, func(watch armed.HeadWatch) armed.HeadWatch { return watch.Read(pull, run, readAt) })
}

// unheard adds the read asked as ask, which failed and so counts no quiet
// across it, and answers the watch it leaves.
func (q *headQuiet) unheard(ask round) armed.HeadWatch {
	return q.hear(ask, armed.HeadWatch.Unheard)
}

// hear steps the watch by step when the read asked as ask was asked after the
// last read the watch took in, and answers the watch as it then stands: an
// older read changes nothing.
func (q *headQuiet) hear(ask round, step func(armed.HeadWatch) armed.HeadWatch) armed.HeadWatch {
	q.mu.Lock()
	defer q.mu.Unlock()

	if ask > q.took {
		q.watch, q.took = step(q.watch), ask
	}

	return q.watch
}

// permittedMethods is the merge methods the repository permits, or
// errNoMergeMethod when it permits none.
func (s *server) permittedMethods(ctx context.Context) ([]forge.MergeMethod, error) {
	methods, err := s.deps.Forge.MergeMethods(ctx)
	if err != nil {
		return nil, err
	}

	if len(methods) == 0 {
		return nil, errNoMergeMethod
	}

	return methods, nil
}

// GetMergeMethods is the merge's preview: the pull request it would merge and
// the methods the repository permits, once it can be merged.
func (s *server) GetMergeMethods(
	ctx context.Context, _ api.GetMergeMethodsRequestObject,
) (api.GetMergeMethodsResponseObject, error) {
	pull, err := s.mergeablePull(ctx)

	var methods []forge.MergeMethod
	if err == nil {
		methods, err = s.permittedMethods(ctx)
	}

	if err != nil {
		return problem.Answer[api.GetMergeMethodsdefaultApplicationProblemPlusJSONResponse](s.refusal(err)), nil
	}

	offered := make([]api.MergeMethod, 0, len(methods))
	for _, method := range methods {
		offered = append(offered, api.MergeMethod(method))
	}

	return api.GetMergeMethods200JSONResponse(api.MergeOffer{
		Pull: report.Pull(pull), Methods: offered, NoCiWaitMinutes: int(armed.NoCIPatience.Minutes()),
	}), nil
}

// MergePullRequest merges the branch's pull request by the method asked, once
// it can still be merged and the repository permits that method.
func (s *server) MergePullRequest(
	ctx context.Context, request api.MergePullRequestRequestObject,
) (api.MergePullRequestResponseObject, error) {
	method := forge.MergeMethod(request.Body.Method)

	pull, err := s.mergeable(ctx, method)
	if err == nil {
		if _, asking := agentAsking(ctx); asking {
			return parkedAs(s.park(ctx, parkedMerge(pull, method)),
				func(parked api.Problem) api.MergePullRequestResponseObject {
					return api.MergePullRequest403ApplicationProblemPlusJSONResponse(parked)
				},
				func(failed api.Problem) api.MergePullRequestResponseObject {
					return problem.Answer[api.MergePullRequestdefaultApplicationProblemPlusJSONResponse](failed)
				}), nil
		}

		pull, err = s.merge(ctx, pull, method)
	}

	if err != nil {
		return problem.Answer[api.MergePullRequestdefaultApplicationProblemPlusJSONResponse](s.refusal(err)), nil
	}

	return api.MergePullRequest200JSONResponse(report.Pull(pull)), nil
}

// mergeable is the branch's pull request, read again, while it can still be
// merged by method, one the repository permits.
func (s *server) mergeable(ctx context.Context, method forge.MergeMethod) (forge.PullRequest, error) {
	pull, err := s.mergeablePull(ctx)
	if err != nil {
		return forge.PullRequest{}, err
	}

	methods, err := s.permittedMethods(ctx)
	if err != nil {
		return forge.PullRequest{}, err
	}

	if !slices.Contains(methods, method) {
		return forge.PullRequest{}, errMethodNotPermitted
	}

	return pull, nil
}

// merge merges pull by method, at the head it was read at, and answers it
// merged.
func (s *server) merge(
	ctx context.Context, pull forge.PullRequest, method forge.MergeMethod,
) (forge.PullRequest, error) {
	err := s.deps.Forge.Merge(ctx, pull, method)
	if err != nil {
		return forge.PullRequest{}, err
	}

	s.forgeAnswer.drop()

	pull.State = forge.StateMerged

	return pull, nil
}

// FinishBranch finishes a merged branch as the terminal's F does: switch to
// the base, catch it up, delete the branch. git's own words on a refusal stay
// off the wire, since a pull names origin; Unexpected hears them.
func (s *server) FinishBranch(
	ctx context.Context, _ api.FinishBranchRequestObject,
) (api.FinishBranchResponseObject, error) {
	branch, err := s.finish(ctx)
	if err != nil {
		return problem.Answer[api.FinishBranchdefaultApplicationProblemPlusJSONResponse](s.refusal(err)), nil
	}

	return api.FinishBranch200JSONResponse(report.Branch(branch)), nil
}

// errFinishRefused is git declining a step of the finish.
var errFinishRefused = errors.New("git refused the finish")

// finish runs the finish once neither loop.RefuseFinish nor
// loop.RefuseMadeAfter finds anything in the way, and answers the branch now
// checked out; a refusal says what was in the way, in madeAfterWords' words,
// and a read of what was made after the merge that failed is its own error,
// for fault to classify.
func (s *server) finish(ctx context.Context) (gitrepo.Branch, error) {
	if s.deps.Git.Finish == nil {
		return gitrepo.Branch{}, errReviewWriteUnavailable
	}

	read, err := s.readPull(ctx, false)
	if err != nil {
		return gitrepo.Branch{}, err
	}

	refused := loop.RefuseFinish(read.pull, read.found, read.branch)
	if refused == nil {
		refused = loop.RefuseMadeAfter(ctx, s.deps.Git.MadeAfter, read.pull)
		if madeAfterUnread(refused) {
			return gitrepo.Branch{}, refused
		}

		refused = madeAfterWords(refused)
	}

	if refused != nil {
		return gitrepo.Branch{}, fmt.Errorf("%w: %w", errNotFinishable, refused)
	}

	s.indexWrites.Lock()
	defer s.indexWrites.Unlock()

	finishing := read.branch.Finishing()

	err = s.deps.Git.Finish(ctx, finishing)
	if err != nil {
		s.unexpected(err)

		return gitrepo.Branch{}, errFinishRefused
	}

	s.forgeAnswer.drop()

	return s.branchAfter(ctx, gitrepo.Branch{Name: finishing.Base}), nil
}

// RerunChecks asks the forge to re-run the failed CI of the branch's open pull
// request, read afresh, and says whether anything was re-run.
func (s *server) RerunChecks(
	ctx context.Context, _ api.RerunChecksRequestObject,
) (api.RerunChecksResponseObject, error) {
	reran, err := s.rerun(ctx)
	if err != nil {
		return problem.Answer[api.RerunChecksdefaultApplicationProblemPlusJSONResponse](s.refusal(err)), nil
	}

	return api.RerunChecks200JSONResponse(api.Rerun{Reran: reran}), nil
}

// rerun re-runs the failed CI once loop.CanRerun allows it.
func (s *server) rerun(ctx context.Context) (bool, error) {
	if s.deps.Forge.Rerun == nil {
		return false, errReviewWriteUnavailable
	}

	read, err := s.readPull(ctx, true)
	if err != nil {
		return false, err
	}

	if !read.found || !loop.CanRerun(read.pull, read.ci) {
		return false, errNothingToRerun
	}

	reran, err := s.deps.Forge.Rerun(ctx, read.pull, read.branch.Head)
	if err != nil {
		return false, err
	}

	s.forgeAnswer.drop()

	return reran, nil
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// GetPullRequestDraft composes the pull request that would be opened for the
// checked-out branch, without opening it, so the browser can edit it before
// confirming. It is a 409 when there is nothing to open; a branch that cannot
// be read is classified by fault.
func (s *server) GetPullRequestDraft(
	ctx context.Context, request api.GetPullRequestDraftRequestObject,
) (api.GetPullRequestDraftResponseObject, error) {
	template := orZero(request.Params.Template)

	draft, branch, err := s.composePullRequest(ctx, template, orZero(request.Params.Base))
	if errors.Is(err, loop.ErrNoSuchTemplate) {
		return api.GetPullRequestDraft404ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeNotFound,
			"the repository has no pull request template of that name")), nil
	}

	if errors.Is(err, gitrepo.ErrNoSuchBase) || errors.Is(err, gitrepo.ErrOptionLikeRef) {
		return api.GetPullRequestDraft404ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeNotFound,
			gitrepo.ErrNoSuchBase.Error())), nil
	}

	if err != nil {
		return s.draftRefusal(err), nil
	}

	answer := draftDTO(draft, branch)
	answer.Templates, answer.Template = s.templateNames(template)

	return api.GetPullRequestDraft200JSONResponse(answer), nil
}

// templateNames is the repository's pull request templates by name, and the
// one a draft asked to start from chosen starts from: the first, when it
// asked for none.
func (s *server) templateNames(chosen string) ([]string, string) {
	names := []string{}

	if s.deps.Forge.Templates != nil {
		for _, template := range s.deps.Forge.Templates() {
			names = append(names, template.Name)
		}
	}

	if chosen == "" && len(names) > 0 {
		chosen = names[0]
	}

	return names, chosen
}

// OpenPullRequest opens a pull request from the checked-out branch with the
// given title, body, base, and draft flag, pushing the branch first when it is
// not yet published. It is a 409 when there is nothing to open, and a 422 when
// the request is incomplete, the push fails, or the forge turns the pull
// request down; a branch that cannot be read, and any other failed open, is
// classified by fault.
func (s *server) OpenPullRequest(
	ctx context.Context, request api.OpenPullRequestRequestObject,
) (api.OpenPullRequestResponseObject, error) {
	if !s.canOpenPull() {
		return openUnprocessable("opening a " + s.noun() + " is not available"), nil
	}

	_, branch, err := s.composePullRequest(ctx, "", "")
	if err != nil {
		return s.openRefusal(err), nil
	}

	if refusal, refused := s.branchOutsideBounds(ctx, branch); refused {
		return problem.Answer[api.OpenPullRequestdefaultApplicationProblemPlusJSONResponse](refusal), nil
	}

	newPull, ok := pullFromRequest(*request.Body, branch)
	if !ok {
		return openUnprocessable("a title and a base branch are required"), nil
	}

	err = loop.EnsurePushed(ctx, s.deps.Git.Push, branch)
	if err != nil {
		return openUnprocessable(pushFailure(err)), nil
	}

	created, err := s.deps.Forge.CreatePullRequest(ctx, newPull)
	if err != nil {
		return s.openFailure(err), nil
	}

	pull := created.Pull

	// The pull request just opened is the forge's answer for the branch from
	// now: the frame its answer wakes shows it without asking a forge whose
	// list may lag behind its open, its CI unread until the next read, and
	// each read after it reads it by its number until the list includes it.
	// It is held first, so a read that starts between the two cannot replace
	// the seed with the lagging list's answer.
	s.opened.open(branch.Name, pull)
	s.forgeAnswer.seed(forgeKey{branch: branch.Name, head: branch.Head}, s.now(), forgeRead{found: true, pull: pull})

	// A pull that opened but whose reviewers, assignees or labels could not all
	// be added is reported open, with a warning, rather than lost to a failure.
	opened := api.OpenedPullRequest{Pull: report.Pull(pull), FollowUps: s.followUps(ctx, branch)}
	opened.Announcement, opened.NotArmed = s.armOnOpen(ctx, branch, pull)

	if created.Shortfall != nil {
		warning := "the " + s.noun() + " opened, but its reviewers, assignees or labels could not all be added"
		opened.Warning = &warning
	}

	return api.OpenPullRequest200JSONResponse(opened), nil
}

// branchOutsideBounds is outsideBounds for the Jira issue branch names, when
// it names one: a pull request opened for it is offered as a link on that
// issue and a move of it, as workflow mcp's open bounds it too.
func (s *server) branchOutsideBounds(ctx context.Context, branch gitrepo.Branch) (api.Problem, bool) {
	issueKey, named := loop.JiraIssue(branch, s.config().Jira.Project)
	if !named {
		return api.Problem{}, false
	}

	return outsideBounds(ctx, string(issueKey))
}

// openConflict is the 409 for a composition the loop refused, worded by its
// cause — the pull request already open, named by its number the way the forge
// marks it, or no branch with commits to propose — and false for any other
// failure, which is a read that fault classifies. The open one is not named by
// its address, which carries the forge's host.
func (s *server) openConflict(err error) (api.Problem, bool) {
	if open, ok := errors.AsType[loop.PullAlreadyOpenError](err); ok {
		number := s.forgeKindNow().Sigil() + strconv.Itoa(open.Pull.Number)

		return problem.New(api.ProblemCodeConflict, number+" is already open for this branch"), true
	}

	if errors.Is(err, loop.ErrNothingToOpen) {
		return problem.New(api.ProblemCodeConflict, "there is no branch with commits to open a "+s.noun()+" for"), true
	}

	return api.Problem{}, false
}

// draftRefusal answers a draft that could not be composed.
func (s *server) draftRefusal(err error) api.GetPullRequestDraftResponseObject {
	if conflict, ok := s.openConflict(err); ok {
		return api.GetPullRequestDraft409ApplicationProblemPlusJSONResponse(conflict)
	}

	return problem.Answer[api.GetPullRequestDraftdefaultApplicationProblemPlusJSONResponse](s.fault(err))
}

// openRefusal answers an open whose pull request could not be composed.
func (s *server) openRefusal(err error) api.OpenPullRequestResponseObject {
	if conflict, ok := s.openConflict(err); ok {
		return api.OpenPullRequest409ApplicationProblemPlusJSONResponse(conflict)
	}

	return problem.Answer[api.OpenPullRequestdefaultApplicationProblemPlusJSONResponse](s.fault(err))
}

// canOpenPull reports whether the seams the open needs are wired: creating the
// pull request, reading the branch, and pushing it first when it is not yet up.
func (s *server) canOpenPull() bool {
	return s.deps.Forge.CreatePullRequest != nil && s.deps.Git.Branch != nil && s.deps.Git.Push != nil
}

// composePullRequest builds the pull request to propose for the checked-out
// branch from its commits, the branch's issue, the repository's template, and
// the code owners of its changes, read past base when one is given.
// It fails with the loop's refusal when there is nothing to open — the tree is
// not on a branch, the branch has no commits, or a pull request is already open
// for it — and with the read's own error when the branch cannot be read. The
// tracker is asked under ctx.
func (s *server) composePullRequest(
	ctx context.Context, template, base string,
) (forge.NewPullRequest, gitrepo.Branch, error) {
	cfg := s.config()

	draft, branch, err := loop.ComposePull(ctx, loop.PullSeams{
		Branch:     s.deps.Git.Branch,
		BranchOnto: s.deps.Git.BranchOnto,
		FindPull:   s.deps.Forge.FindPullRequest,
		Templates:  s.deps.Forge.Templates,
		Issue:      s.deps.Jira.Issue,
		BrowseURL:  s.deps.Jira.BrowseURL,
		Owners:     s.ownerSeams(),
	}, loop.PullOptions{
		Project:     cfg.Jira.Project,
		TitleSource: convention.TitleSource(cfg.PullRequest.TitleSource),
		Template:    template,
		Base:        strings.TrimSpace(base),
	})

	return draft, branch, err
}

// ownerSeams read the code owners of the branch's changes, leaving out the
// author the server already knows once it has asked.
func (s *server) ownerSeams() loop.OwnerSeams {
	owners := loop.OwnerSeams{
		ChangedPaths: s.deps.Git.ChangedPaths, CodeOwnersAt: s.deps.Git.CodeOwnersAt, Author: nil, IsGroup: nil,
	}
	if s.deps.Forge.Author != nil {
		owners.Author = s.cachedAuthor
	}

	return owners
}

// pullFromRequest builds the pull request to open from the request body and the
// checked-out branch, whose name is always the head — the caller does not choose
// it. A reviewer named org/team is requested as a team. It reports false when
// the title or the base is missing.
func pullFromRequest(body api.OpenPullRequestRequest, branch gitrepo.Branch) (forge.NewPullRequest, bool) {
	title := strings.TrimSpace(body.Title)
	base := strings.TrimSpace(body.Base)

	if title == "" || base == "" {
		return forge.NewPullRequest{}, false
	}

	users, teams := loop.SplitReviewers(trimmedList(body.Reviewers))

	return forge.NewPullRequest{
		Title:         title,
		Body:          orZero(body.Body),
		Head:          forge.Head{Branch: branch.Name},
		Base:          base,
		Draft:         orZero(body.Draft),
		Reviewers:     users,
		TeamReviewers: teams,
		Assignees:     trimmedList(body.Assignees),
		Labels:        trimmedList(body.Labels),
	}, true
}

// trimmedList reads an optional list of names into its trimmed, non-empty
// entries, so a stray comma in the web form never sends the forge a blank
// reviewer, assignee or label.
func trimmedList(list *[]string) []string {
	var cleaned []string

	for _, entry := range orZero(list) {
		if trimmed := strings.TrimSpace(entry); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}

	return cleaned
}

// draftDTO maps the composed draft and its branch onto the wire, its reviewers
// people then teams, as one list the page edits.
func draftDTO(draft forge.NewPullRequest, branch gitrepo.Branch) api.PullRequestDraft {
	return api.PullRequestDraft{
		Title:     draft.Title,
		Body:      draft.Body,
		Base:      draft.Base,
		Head:      draft.Head.Branch,
		Draft:     draft.Draft,
		NeedsPush: !branch.Pushed(),
		Templates: []string{}, Template: "",
		Reviewers: append(append(make([]string, 0, len(draft.Reviewers)+len(draft.TeamReviewers)),
			draft.Reviewers...), draft.TeamReviewers...),
	}
}

// openUnprocessable is the 422 response for a pull request the server will not
// open.
func openUnprocessable(message string) api.OpenPullRequest422ApplicationProblemPlusJSONResponse {
	return api.OpenPullRequest422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable, message))
}

// openFailure answers an open the forge did not make. A pull request the forge
// turned down keeps the forge's reason, which the caller can act on; a
// reviewer or assignee it does not know never stops one opening. Every other
// failure is classified by fault, whose detail names no host: an unreachable
// forge, a redirect the client refused and a missing repository all carry one
// in their text, and a forge that cannot be told is not set up.
func (s *server) openFailure(err error) api.OpenPullRequestResponseObject {
	switch {
	case errors.Is(err, forge.ErrRejected):
		return openUnprocessable(err.Error())
	default:
		return problem.Answer[api.OpenPullRequestdefaultApplicationProblemPlusJSONResponse](s.fault(err))
	}
}

// openedPulls is each pull request opened here that the forge's list of its
// branch's pull requests has not yet been seen to include, by its branch's
// name: a forge answers an open at once, but its list can lag behind the
// open, so until the list includes the pull request, a read of its branch
// reads it by its number. A server switched to starts with none.
type openedPulls struct {
	mu    sync.Mutex
	pulls map[string]forge.PullRequest
}

// newOpenedPulls holds no pull request opened here yet.
func newOpenedPulls() *openedPulls {
	return &openedPulls{pulls: map[string]forge.PullRequest{}}
}

// open holds pull as opened here for branch, in place of any held for it.
func (o *openedPulls) open(branch string, pull forge.PullRequest) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.pulls[branch] = pull
}

// awaited is the pull request opened here for branch that the forge's list
// has not yet been seen to include, if there is one.
func (o *openedPulls) awaited(branch string) (forge.PullRequest, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	pull, held := o.pulls[branch]

	return pull, held
}

// settle stops reading the pull request of this number by its number, for
// the list now includes it or it closed: one opened for branch since, which
// has another number, is still held.
func (o *openedPulls) settle(branch string, number int) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.pulls[branch].Number == number {
		delete(o.pulls, branch)
	}
}

// forget holds none: forge settings newly in effect may point at another
// repository, where a number held names another pull request, or none.
func (o *openedPulls) forget() {
	o.mu.Lock()
	defer o.mu.Unlock()

	clear(o.pulls)
}

// findPull is the branch's pull request as the forge's list has it, unless a
// pull request opened here is awaited for the branch and the list does not
// include it: then it is that pull request as the forge reads it by its
// number, or, once it has closed unmerged, what the list says, as for any pull
// request the list passes over. When the read by its number fails, so does
// the whole read, and the answer held for the branch, the open's own, stands.
// When the list cannot be read but the read by number answers, that answer is
// whole, so the list's failure is not reported: it shows once the hold
// settles, as with no pull request opened here.
func (s *server) findPull(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
	listed, found, listErr := s.deps.Forge.FindPullRequest(ctx, branch)

	opened, awaited := s.opened.awaited(branch)
	if !awaited {
		return listed, found, listErr
	}

	if listErr == nil && found && listed.Number == opened.Number {
		s.opened.settle(branch, opened.Number)

		return listed, found, nil
	}

	pull, err := s.readOpened(ctx, opened)
	if err != nil {
		return forge.PullRequest{}, false, err
	}

	if pull.State == forge.StateClosed {
		s.opened.settle(branch, opened.Number)

		return listed, found, listErr
	}

	return pull, true, nil
}

// readOpened is the pull request opened here as the forge reads it by its
// number, or as its open answered when there is no such read to make.
func (s *server) readOpened(ctx context.Context, opened forge.PullRequest) (forge.PullRequest, error) {
	if s.deps.Forge.ReadPullRequest == nil {
		return opened, nil
	}

	return s.deps.Forge.ReadPullRequest(ctx, opened.Number)
}

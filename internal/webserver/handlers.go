// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// GetHealth reports the build, whether writes are held back, which forge the
// repository is on, and that forge's own words for a proposed change, so the
// browser names it as the terminal does; and whether the desktop's own
// folder dialog can be opened.
func (s *server) GetHealth(_ context.Context, _ api.GetHealthRequestObject) (api.GetHealthResponseObject, error) {
	kind := s.forgeKindNow()

	return api.GetHealth200JSONResponse{
		Version:      s.info.Version,
		DryRun:       s.info.DryRun,
		ForgeKind:    forgeKindDTO(kind),
		ForgeNoun:    kind.Noun(),
		ForgeSigil:   kind.Sigil(),
		FolderDialog: s.folderDialogOffered(),
	}, nil
}

// forgeKindDTO maps which forge the repository is on onto its wire word. A
// map, so exhaustive keeps it complete.
func forgeKindDTO(kind forge.Kind) api.HealthForgeKind {
	return map[forge.Kind]api.HealthForgeKind{
		forge.KindGitHub:  api.HealthForgeKindGithub,
		forge.KindGitLab:  api.HealthForgeKindGitlab,
		forge.KindUnknown: api.HealthForgeKindUnknown,
	}[kind]
}

// ListViews lists the configured issue views, or the one built-in list.
func (s *server) ListViews(_ context.Context, _ api.ListViewsRequestObject) (api.ListViewsResponseObject, error) {
	return api.ListViews200JSONResponse{Views: viewsDTO(s.config())}, nil
}

// ListIssues returns one page of the issues a view matches: its first, or the
// one after the issue the request's cursor names.
func (s *server) ListIssues(
	ctx context.Context, request api.ListIssuesRequestObject,
) (api.ListIssuesResponseObject, error) {
	view := orZero(request.Params.View)

	listed, ok := jira.ViewNamed(s.config().Jira.Views, view)
	if !ok {
		return api.ListIssues404ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeNotFound, unknownView(view))), nil
	}

	after, err := cursorOf(request.Params.After)
	if err != nil {
		return problem.Answer[api.ListIssuesdefaultApplicationProblemPlusJSONResponse](
			problem.New(api.ProblemCodeBadRequest, err.Error())), nil
	}

	if s.deps.Jira.SearchAfter == nil {
		return api.ListIssues200JSONResponse(report.IssuesPage(jira.SearchResult{})), nil
	}

	result, err := s.deps.Jira.SearchAfter(ctx, listed.JQL, after)
	if err != nil {
		return problem.Answer[api.ListIssuesdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.ListIssues200JSONResponse(report.IssuesPage(result)), nil
}

// cursorOf is the cursor a request's after names, or the zero Cursor, which
// asks for the first page, when it names none.
func cursorOf(after *string) (jira.Cursor, error) {
	if after == nil {
		return jira.Cursor{}, nil
	}

	cursor, err := jira.ParseCursor(*after)
	if err != nil {
		return jira.Cursor{}, fmt.Errorf("after: %w", err)
	}

	return cursor, nil
}

// GetIssue returns one issue in full.
func (s *server) GetIssue(ctx context.Context, request api.GetIssueRequestObject) (api.GetIssueResponseObject, error) {
	if s.deps.Jira.Issue == nil {
		return problem.Answer[api.GetIssuedefaultApplicationProblemPlusJSONResponse](
			problem.New(api.ProblemCodeUnprocessable, "no issue tracker is configured")), nil
	}

	detail, err := s.deps.Jira.Issue(ctx, jira.Key(request.Key))
	if err != nil {
		if errors.Is(err, jira.ErrNotFound) || errors.Is(err, forge.ErrNoRepository) {
			return api.GetIssue404ApplicationProblemPlusJSONResponse(
				problem.New(api.ProblemCodeNotFound, "issue "+request.Key+" was not found")), nil
		}

		return problem.Answer[api.GetIssuedefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.GetIssue200JSONResponse(report.IssueDetail(detail, s.browseURL(detail.Issue.Key))), nil
}

// GetBranch returns the current branch, or an empty one when no repository is
// configured.
func (s *server) GetBranch(ctx context.Context, _ api.GetBranchRequestObject) (api.GetBranchResponseObject, error) {
	branch, err := s.readBranch(ctx)
	if err != nil {
		return problem.Answer[api.GetBranchdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.GetBranch200JSONResponse(report.Branch(branch)), nil
}

// readBranch is the checked-out branch, or an empty one when no repository is
// configured: the one read behind GET /api/branch and the event stream's frame
// (frameBranch), which reads it once for every panel that describes it.
func (s *server) readBranch(ctx context.Context) (gitrepo.Branch, error) {
	if s.deps.Git.Branch == nil {
		return gitrepo.Branch{}, nil
	}

	return s.deps.Git.Branch(ctx)
}

// branchAfter re-reads the branch once a write to it has landed. A re-read
// that fails does not undo the write, so fallback — the branch as the caller
// knows it — is answered rather than a completed write reported as failed; the
// event stream brings the rest.
func (s *server) branchAfter(ctx context.Context, fallback gitrepo.Branch) gitrepo.Branch {
	after, err := s.deps.Git.Branch(ctx)
	if err != nil {
		return fallback
	}

	return after
}

// ListChanges returns the working tree's changes, or none when no repository is
// configured.
func (s *server) ListChanges(
	ctx context.Context, _ api.ListChangesRequestObject,
) (api.ListChangesResponseObject, error) {
	changes, err := s.readChanges(ctx)
	if err != nil {
		return problem.Answer[api.ListChangesdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.ListChanges200JSONResponse(changesDTO(changes)), nil
}

// readChanges is the working tree's changes, or none when no repository is
// configured: the one read behind GET /api/changes and the event stream's
// changes panel.
func (s *server) readChanges(ctx context.Context) ([]gitrepo.Change, error) {
	if s.deps.Git.Changes == nil {
		return nil, nil
	}

	return s.deps.Git.Changes(ctx)
}

// GetReview returns the branch's pull request and its CI, if one is found.
func (s *server) GetReview(ctx context.Context, _ api.GetReviewRequestObject) (api.GetReviewResponseObject, error) {
	review, err := s.readReview(ctx)
	if err != nil {
		return problem.Answer[api.GetReviewdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.GetReview200JSONResponse(review), nil
}

// readReview is the checked-out branch's pull request and its CI, and whether
// it was announced at the moment it is at, as the event stream reads it, or
// none found when no repository or forge is configured: the read behind GET
// /api/review. Without a forge the branch is not read, since nothing would
// ask about it.
func (s *server) readReview(ctx context.Context) (api.Review, error) {
	if s.deps.Git.Branch == nil || s.deps.Forge.FindPullRequest == nil {
		return report.Review(report.ReviewRead{}), nil
	}

	branch, err := s.deps.Git.Branch(ctx)
	if err != nil {
		return api.Review{}, err
	}

	read, err := s.readForge(ctx, branch)
	if err != nil {
		return api.Review{}, err
	}

	review := s.reviewDTO(branch, read)
	review.Announced = s.reviewAnnounced(ctx, read)

	return review, nil
}

// forgeRead is what one read of the forge found for a branch, in the forge's
// own terms: whether it has a pull request, which one, and its CI. The CI is
// read only for an open pull request; when it is not read, or its read fails,
// ciRead is false and the CI is the zero CI, which reports none, and a read
// that failed leaves its error in ciErr. noCI is the read's head reported no
// check for as long as armed.HeadWatch waits, by the server's own watch, which
// a read that failed leaves as it was: the stream's cache shows that mark
// beside the CI it holds in the failed read's place. For a merged one whose
// branch loop.RefuseFinish finds nothing in the way of, madeAfter is what
// madeAfterWords says of the commits made on it after it merged.
type forgeRead struct {
	found     bool
	pull      forge.PullRequest
	ci        forge.CI
	ciRead    bool
	ciErr     error
	noCI      bool
	madeAfter error
}

// readForge is the branch's pull request and its CI, or none found when no
// forge is configured: the one read behind GET /api/review and the event
// stream's forge cache, which hands it the branch its frame read. A pull
// request opened here is read by its number until the forge's list includes
// it (findPull). A merged pull request has no live CI, so it is not asked
// about, as the terminal does not ask, but the commits made on its branch
// since are, fetching the commit it merged at where this clone lacks it; a CI
// read that fails leaves the pull request without it rather than failing the
// whole read.
func (s *server) readForge(ctx context.Context, branch gitrepo.Branch) (forgeRead, error) {
	if s.deps.Forge.FindPullRequest == nil {
		return forgeRead{}, nil
	}

	ask := s.quiet.ask()

	pull, found, err := s.findPull(ctx, branch.Name)
	if err != nil || !found {
		return forgeRead{}, err
	}

	read := forgeRead{found: true, pull: pull}
	if loop.RefuseFinish(pull, true, branch) == nil {
		read.madeAfter = madeAfterWords(loop.RefuseMadeAfter(ctx, s.deps.Git.MadeAfter, pull))
	}

	if s.deps.Forge.CheckStatus == nil || !pull.IsOpen() {
		return read, nil
	}

	status, ciErr := s.deps.Forge.CheckStatus(ctx, pull, branch.Head)
	if ciErr != nil {
		read.noCI = s.quiet.unheard(ask).NoCI(pull)
	} else {
		read.ci, read.ciRead = status, true
		read.noCI = s.quiet.heard(ask, pull, status, s.now()).NoCI(pull)
	}

	read.ciErr = ciErr

	return read, nil
}

// reviewDTO maps what the forge said of branch onto the wire: the pull
// request with the issue it is for, its CI when it was read, the problem of a
// CI read that failed, and why a merged one's branch cannot be finished.
func (s *server) reviewDTO(branch gitrepo.Branch, read forgeRead) api.Review {
	shaped := report.ReviewRead{Found: read.found, Pull: read.pull}
	if read.ciRead {
		shaped.CI = &read.ci
	}

	result := report.Review(shaped)
	if !read.found {
		return result
	}

	result.Issue, result.CiError = s.linkedIssue(branch, read.pull), panelProblem(read.ciErr)
	result.FinishRefusal = finishRefusal(read, branch)

	if result.Ci != nil {
		result.Ci.NoCi = read.noCI
	}

	return result
}

// What madeAfterWords says in place of a read of the commits made after a
// merge that failed: git's own words name the remote, and stay off the wire.
var (
	// errMadeAfterUnread is a merged branch whose commits made since the
	// merge could not be read, so nothing says a finish would lose none.
	errMadeAfterUnread = errors.New("the commits made after it merged could not be read; try again")
	// errMergedUnfetched is a merged branch whose pull request merged at a
	// commit this clone lacks and could not fetch.
	errMergedUnfetched = errors.New("the commit it merged at is not in this clone, and could not be fetched; " +
		"finish it with F in the terminal's Review pane to see git's reason")
)

// madeAfterWords is refused, loop.RefuseMadeAfter's refusal of finishing a
// merged branch, in words the wire may carry: the commits made after the
// merge, named, and errMergedUnfetched or errMadeAfterUnread for a read that
// failed. Nil when nothing was made after it.
func madeAfterWords(refused error) error {
	switch {
	case madeAfterUnread(refused):
		return errMadeAfterUnread
	case errors.Is(refused, gitrepo.ErrNotFetched):
		return errMergedUnfetched
	default:
		return refused
	}
}

// madeAfterUnread reports refused, loop.RefuseMadeAfter's, a read that failed
// rather than a branch in the way: neither commits made after the merge nor a
// merged commit that could not be fetched.
func madeAfterUnread(refused error) bool {
	return refused != nil && !errors.Is(refused, loop.ErrMadeAfterMerge) && !errors.Is(refused, gitrepo.ErrNotFetched)
}

// finishRefusal is why the read's merged pull request's branch cannot be
// finished, in loop.RefuseFinish's words, then madeAfterWords', or nil
// when it can be or the pull request has not merged, where there is nothing
// to finish yet.
func finishRefusal(read forgeRead, branch gitrepo.Branch) *string {
	if read.pull.State != forge.StateMerged {
		return nil
	}

	refused := cmp.Or(loop.RefuseFinish(read.pull, true, branch), read.madeAfter)
	if refused == nil {
		return nil
	}

	reason := refused.Error()

	return &reason
}

// ListReviews returns the pull requests on the forge that ask for your review,
// the longest-waiting first — the queue `workflow reviews` prints and the
// interface's Reviews pane lists. With no forge to ask, it answers that the
// queue is not available rather than failing: that is where the server runs,
// not something the page asked for wrongly.
func (s *server) ListReviews(
	ctx context.Context, _ api.ListReviewsRequestObject,
) (api.ListReviewsResponseObject, error) {
	if s.deps.Forge.ReviewRequests == nil {
		return api.ListReviews200JSONResponse(report.NoReviewQueue()), nil
	}

	queue, err := s.deps.Forge.ReviewRequests(ctx)
	if noForgeToAsk(err) {
		return api.ListReviews200JSONResponse(report.NoReviewQueue()), nil
	}

	if err != nil {
		return problem.Answer[api.ListReviewsdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.ListReviews200JSONResponse(report.ReviewQueue(queue)), nil
}

// noForgeToAsk reports a review read that found no forge to ask: no remote —
// outside a repository, or with no base remote — or a base remote on a host
// that is not a forge workflow can read.
func noForgeToAsk(err error) bool {
	return errors.Is(err, forge.ErrNotARemote) || errors.Is(err, forge.ErrUnknownForge)
}

// GetMessaging returns the service, and where and as whom an announcement would
// post.
func (s *server) GetMessaging(
	ctx context.Context, _ api.GetMessagingRequestObject,
) (api.GetMessagingResponseObject, error) {
	return api.GetMessaging200JSONResponse(s.readMessaging(ctx)), nil
}

// readMessaging is the messaging destination: the one read behind GET
// /api/messaging and the event stream's messaging panel.
func (s *server) readMessaging(ctx context.Context) api.MessagingDestination {
	return messagingDTO(s.config(), s.readAuthor(ctx))
}

// readAuthor resolves who a post would come from, or an empty string when the
// forge is not configured or cannot say.
func (s *server) readAuthor(ctx context.Context) string {
	if s.deps.Forge.Author == nil {
		return ""
	}

	name, err := s.cachedAuthor(ctx)
	if err != nil {
		return ""
	}

	return name
}

// viewsDTO is the views a configuration offers, as jira.Views derives them
// for every surface.
func viewsDTO(cfg config.Config) []api.JiraView {
	views := jira.Views(cfg.Jira.Views)

	out := make([]api.JiraView, 0, len(views))
	for _, view := range views {
		out = append(out, api.JiraView{Name: view.Name, Jql: view.JQL})
	}

	return out
}

// unknownView is the detail for a view name the configuration does not carry.
func unknownView(name string) string {
	return fmt.Sprintf("no view is named %q", name)
}

// errNoSuchCheck is a log asked for by an id no check of the current pull
// request has, which is never read: the id is the client's, and only a check
// the forge lists now is the forge's to answer for.
var errNoSuchCheck = errors.New("no check of the current pull request has that id")

// GetCheckLog reads the end of a failed check's log, for a check the current
// pull request's CI lists now, on demand rather than as CI is polled.
func (s *server) GetCheckLog(
	ctx context.Context, request api.GetCheckLogRequestObject,
) (api.GetCheckLogResponseObject, error) {
	check, err := s.currentCheck(ctx, request.ID)
	if errors.Is(err, errNoSuchCheck) {
		return api.GetCheckLog404ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeNotFound, err.Error())), nil
	}

	if err == nil && (s.deps.Forge.JobLog == nil || !check.LogAvailable) {
		err = forge.ErrNoLog
	}

	if errors.Is(err, forge.ErrNoLog) {
		return api.GetCheckLog422ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeUnprocessable, err.Error())), nil
	}

	var log forge.JobLog
	if err == nil {
		log, err = s.deps.Forge.JobLog(ctx, check)
	}

	if err != nil {
		return problem.Answer[api.GetCheckLogdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.GetCheckLog200JSONResponse(api.JobLog{Text: log.Text, Truncated: log.Truncated}), nil
}

// currentCheck is the check with checkID among the current pull request's CI,
// read afresh, or errNoSuchCheck.
func (s *server) currentCheck(ctx context.Context, checkID string) (forge.Check, error) {
	if s.deps.Git.Branch == nil || s.deps.Forge.FindPullRequest == nil || s.deps.Forge.CheckStatus == nil {
		return forge.Check{}, errNoSuchCheck
	}

	branch, err := s.deps.Git.Branch(ctx)
	if err != nil {
		return forge.Check{}, err
	}

	pull, found, err := s.deps.Forge.FindPullRequest(ctx, branch.Name)
	if err != nil {
		return forge.Check{}, err
	}

	if !found {
		return forge.Check{}, errNoSuchCheck
	}

	status, err := s.deps.Forge.CheckStatus(ctx, pull, branch.Head)
	if err != nil {
		return forge.Check{}, err
	}

	index := slices.IndexFunc(status.Checks, func(check forge.Check) bool { return check.ID != "" && check.ID == checkID })
	if index < 0 {
		return forge.Check{}, errNoSuchCheck
	}

	return status.Checks[index], nil
}

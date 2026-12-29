// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/tier"
)

var (
	// errNoRepository is a tool that needs the repository where workflow
	// runs outside one.
	errNoRepository = fmt.Errorf("%w: workflow mcp is not running in a git repository", errRefused)
	// errNoSuchCheck is a log asked for by an id no check of the current pull
	// request has, which is never read.
	errNoSuchCheck = fmt.Errorf("%w: %w; read the checks with review_read", errRefused, loop.ErrNoSuchCheck)
	// errNoLog is a check the forge keeps no log for.
	errNoLog = fmt.Errorf("%w: %w", errRefused, forge.ErrNoLog)
)

// noInput is a tool that takes no arguments.
type noInput struct{}

// branchAnswer is the checked-out branch.
type branchAnswer struct {
	Branch    api.Branch `json:"branch"`
	Untrusted []string   `json:"untrusted"`
}

// reviewAnswer is the branch's pull request and its CI, and why the CI could
// not be read where it could not.
type reviewAnswer struct {
	Review    api.Review `json:"review"`
	CIError   string     `json:"ci_error,omitempty"`
	Untrusted []string   `json:"untrusted"`
}

// checkInput names a check of the current pull request.
type checkInput struct {
	ID string `json:"id" jsonschema:"the check's id, as review_read lists it"`
}

// checkLogAnswer is the end of a failed check's log.
type checkLogAnswer struct {
	Log       api.JobLog `json:"log"`
	Untrusted []string   `json:"untrusted"`
}

// queueAnswer is the review queue.
type queueAnswer struct {
	Queue     api.ReviewQueue `json:"queue"`
	Untrusted []string        `json:"untrusted"`
}

// offerReviewReads adds the reads of the branch, its pull request and the
// review queue.
func (t tools) offerReviewReads(server *mcp.Server) {
	offer(server, t, toolSpec{
		name: "branch_read", write: tier.NoWrite,
		about: "Read the checked-out branch and its commits, as workflow status reads it.",
	}, t.branchRead)
	offer(server, t, toolSpec{
		name: "review_read", write: tier.NoWrite,
		about: "Read the checked-out branch's pull request and, while it is open, its CI.",
	}, t.reviewRead)
	offer(server, t, toolSpec{
		name: "check_log", write: tier.NoWrite,
		about: "Read the end of the log of a check the current pull request's CI lists now.",
	}, t.checkLog)
	offer(server, t, toolSpec{
		name: "review_queue", write: tier.NoWrite,
		about: "List the pull requests waiting on your review, the longest-waiting first.",
	}, t.reviewQueue)
}

// branchRead reads the checked-out branch.
func (t tools) branchRead(ctx context.Context, _ noInput) (branchAnswer, error) {
	if t.deps.Git.Branch == nil {
		return branchAnswer{}, errNoRepository
	}

	branch, err := t.deps.Git.Branch(ctx)
	if err != nil {
		return branchAnswer{}, err
	}

	return branchAnswer{Branch: report.Branch(branch), Untrusted: branchUntrusted()}, nil
}

// branchUntrusted are the fields of the branch that others chose: a commit's
// subject, and every name of a branch or a remote, which a collaborator who
// pushed a branch or the remote a clone came from chose, with the commands
// that name them.
func branchUntrusted() []string {
	return []string{
		"branch.name", "branch.base", "branch.base_remote", "branch.push_remote", "branch.upstream",
		"branch.rebasing", "branch.issue_link", "branch.finish_commands[]", "branch.commits[].subject",
	}
}

// reviewRead reads the checked-out branch's pull request and, while it is
// open, its CI: none found where there is no repository or forge to ask, as
// the web finds none, and a CI read that failed said beside the pull request
// rather than failing it. Whether a pull request found was announced is
// the store's to say, as the web says it, and unknown where there is no
// store, or it could not be read.
func (t tools) reviewRead(ctx context.Context, _ noInput) (reviewAnswer, error) {
	answer := reviewAnswer{Untrusted: []string{
		"review.pull.title", "review.pull.url", "review.ci.checks[].id", "review.ci.checks[].name",
		"review.ci.checks[].reason", "review.ci.checks[].stage", "review.ci.checks[].url", "review.issue.key",
		"review.issue.url", "review.finish_refusal", "review.ci_error.detail", "review.ci_error.fields[].detail",
		"ci_error",
	}}

	if t.deps.Git.Branch == nil || t.deps.Forge.FindPullRequest == nil {
		answer.Review = report.Review(report.ReviewRead{})

		return answer, nil
	}

	branch, err := t.deps.Git.Branch(ctx)
	if err != nil {
		return reviewAnswer{}, err
	}

	pull, found, err := t.deps.Forge.FindPullRequest(ctx, branch.Name)
	if noForgeToAsk(err) {
		answer.Review = report.Review(report.ReviewRead{})

		return answer, nil
	}

	if err != nil {
		return reviewAnswer{}, err
	}

	read := report.ReviewRead{Found: found, Pull: pull}
	if found && pull.IsOpen() && t.deps.Forge.CheckStatus != nil {
		var ciErr error

		read.CI, ciErr = t.readCI(ctx, pull, branch.Head)
		answer.CIError = describe(ciErr)
	}

	answer.Review = report.Review(read)
	if found {
		answer.Review.Announced = t.announced(ctx, pull)
	}

	return answer, nil
}

// announced is how pull, found, stands announced among the claims the
// store holds, read under ctx: unknown without a store to read, or where it
// could not be read, since the claim a post takes is what decides.
func (t tools) announced(ctx context.Context, pull forge.PullRequest) api.ReviewAnnounced {
	if t.deps.Announced == nil {
		return api.ReviewAnnouncedUnknown
	}

	records, err := t.deps.Announced(ctx)
	if err != nil {
		return api.ReviewAnnouncedUnknown
	}

	return report.Announced(loop.StandingOf(records, pull, true))
}

// noForgeToAsk reports a forge read that found no forge to ask, as the web
// tells it: no remote, outside a repository or with no base remote, or a
// base remote on a host that is no forge workflow can read.
func noForgeToAsk(err error) bool {
	return errors.Is(err, forge.ErrNotARemote) || errors.Is(err, forge.ErrUnknownForge)
}

// readCI is pull's CI at head, or nil and why where it could not be read.
func (t tools) readCI(ctx context.Context, pull forge.PullRequest, head string) (*forge.CI, error) {
	status, err := t.deps.Forge.CheckStatus(ctx, pull, head)
	if err != nil {
		return nil, err
	}

	return &status, nil
}

// describe is err in report's words, or "" for none.
func describe(err error) string {
	if err == nil {
		return ""
	}

	return report.FaultDetail(err)
}

// checkLog reads the end of the log of the check input names, among those
// the current pull request's CI lists now: an id it does not list is
// refused, and no log read.
func (t tools) checkLog(ctx context.Context, input checkInput) (checkLogAnswer, error) {
	check, err := loop.CurrentCheck(ctx, loop.CheckSeams{
		Branch: t.deps.Git.Branch, FindPullRequest: t.deps.Forge.FindPullRequest, CheckStatus: t.deps.Forge.CheckStatus,
	}, input.ID)

	switch {
	case errors.Is(err, loop.ErrNoSuchCheck):
		return checkLogAnswer{}, errNoSuchCheck
	case err != nil:
		return checkLogAnswer{}, err
	case t.deps.Forge.JobLog == nil || !check.LogAvailable:
		return checkLogAnswer{}, errNoLog
	}

	log, err := t.deps.Forge.JobLog(ctx, check)
	if err != nil {
		return checkLogAnswer{}, err
	}

	return checkLogAnswer{Log: api.JobLog{Text: log.Text, Truncated: log.Truncated}, Untrusted: []string{"log.text"}}, nil
}

// reviewQueue reads the pull requests waiting on your review: not available
// where there is no forge to ask, as the web answers.
func (t tools) reviewQueue(ctx context.Context, _ noInput) (queueAnswer, error) {
	answer := queueAnswer{Untrusted: []string{
		"queue.requests[].title", "queue.requests[].author", "queue.requests[].repository", "queue.requests[].url",
		"queue.requests[].facets[].label", "queue.requests[].facets[].value",
		"queue.facet_order[].label", "queue.facet_order[].value",
	}}
	if t.deps.Forge.ReviewRequests == nil {
		answer.Queue = report.NoReviewQueue()

		return answer, nil
	}

	queue, err := t.deps.Forge.ReviewRequests(ctx)
	if noForgeToAsk(err) {
		answer.Queue = report.NoReviewQueue()

		return answer, nil
	}

	if err != nil {
		return queueAnswer{}, err
	}

	answer.Queue = report.ReviewQueue(queue)

	return answer, nil
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// errNoForge is a tool that needs the forge where none is set up.
var errNoForge = fmt.Errorf("%w: no forge is set up for this repository; run workflow doctor", errRefused)

// openAnswer is the pull request opened, with what followed it, or under
// --dry-run what would be opened.
type openAnswer struct {
	Done      bool        `json:"done"`
	Said      string      `json:"said"`
	Opened    *openedPull `json:"opened,omitempty"`
	Untrusted []string    `json:"untrusted"`
}

// openedPull is a pull request opened, what followed it, and what of it
// could not be added once it opened.
type openedPull struct {
	Pull      api.PullRequest `json:"pull"`
	FollowUps []followUp      `json:"follow_ups"`
	Warning   string          `json:"warning,omitempty"`
}

// followUp is what followed an open: linked on the issue, or the issue
// moved to the review status, and whether it was done.
type followUp struct {
	Action   api.FollowUpAction `json:"action"`
	IssueKey string             `json:"issue_key"`
	Status   string             `json:"status,omitempty"`
	Done     bool               `json:"done"`
}

// offerPullRequestOpen adds pull_request_open.
func (t tools) offerPullRequestOpen(server *mcp.Server) {
	offer(server, t, toolSpec{
		name: "pull_request_open", write: tier.OpenPullRequest,
		about: "Push the checked-out branch and open its pull request, as workflow pr --yes does: then link it " +
			"on the branch's Jira issue and move the issue to the review status. No announcement is armed." +
			seenByOthers,
	}, t.pullRequestOpen)
}

// pullRequestOpen opens the checked-out branch's pull request, composed as
// workflow pr composes it, and follows it up as pr --yes does. It never arms
// an announcement: nothing here reaches messaging.
func (t tools) pullRequestOpen(ctx context.Context, _ noInput) (openAnswer, error) {
	// The wiring binds the branch's read and its push together.
	if t.deps.Git.Branch == nil {
		return openAnswer{}, errNoRepository
	}

	if t.deps.Forge.CreatePullRequest == nil {
		return openAnswer{}, errNoForge
	}

	request, branch, err := t.composePull(ctx)
	if err != nil {
		return openAnswer{}, err
	}

	if issueKey, named := loop.JiraIssue(branch, t.deps.Config.Jira.Project); named {
		err = t.withinBounds(issueKey)
		if err != nil {
			return openAnswer{}, err
		}
	}

	answer := openAnswer{Said: "open " + request.Title, Untrusted: []string{
		saidField, "opened.pull.title", "opened.pull.url", "opened.warning", "opened.follow_ups[].issue_key",
		"opened.follow_ups[].status",
	}}
	if t.deps.DryRun {
		answer.Said = "dry run: would " + pushClause(branch) + answer.Said

		return answer, nil
	}

	answer.Opened, err = t.openPull(ctx, request, branch)
	if err != nil {
		return openAnswer{}, err
	}

	answer.Done, answer.Said = true, "opened "+t.deps.Forge.Kind.Sigil()+strconv.Itoa(answer.Opened.Pull.Number)

	return answer, nil
}

// composePull is the pull request workflow pr would open, from the
// configuration's title source and the repository's first template, and the
// branch it opens from; refused where there is nothing to open, or one is
// open already.
func (t tools) composePull(ctx context.Context) (forge.NewPullRequest, gitrepo.Branch, error) {
	cfg := t.deps.Config

	request, branch, err := loop.ComposePull(ctx, loop.PullSeams{
		Branch: t.deps.Git.Branch, BranchOnto: t.deps.Git.BranchOnto, FindPull: t.deps.Forge.FindPullRequest,
		Templates: t.deps.Forge.Templates, Issue: t.deps.Jira.Issue, BrowseURL: t.deps.Jira.BrowseURL,
		Owners: loop.OwnerSeams{
			ChangedPaths: t.deps.Git.ChangedPaths, CodeOwnersAt: t.deps.Git.CodeOwnersAt, Author: t.deps.Forge.Author,
		},
	}, loop.PullOptions{Project: cfg.Jira.Project, TitleSource: convention.TitleSource(cfg.PullRequest.TitleSource)})
	if errors.Is(err, loop.ErrNothingToOpen) || errors.Is(err, loop.ErrPullAlreadyOpen) {
		return forge.NewPullRequest{}, gitrepo.Branch{}, refused(err)
	}

	return request, branch, err
}

// openPull pushes branch where its remote lacks it, opens request, and
// follows it up: linked on the branch's Jira issue, and the issue moved to
// the review status, each where it applies. A follow-up that fails leaves
// the pull request open, said undone.
func (t tools) openPull(
	ctx context.Context, request forge.NewPullRequest, branch gitrepo.Branch,
) (*openedPull, error) {
	err := loop.EnsurePushed(ctx, t.deps.Git.Push, branch)
	if errors.Is(err, loop.ErrPushFailed) {
		return nil, refused(err)
	}

	if err != nil {
		return nil, err
	}

	created, err := t.deps.Forge.CreatePullRequest(ctx, request)
	if err != nil {
		return nil, err
	}

	issueKey, _ := loop.JiraIssue(branch, t.deps.Config.Jira.Project)
	opened := &openedPull{
		Pull: report.Pull(created.Pull), FollowUps: t.followUps(ctx, issueKey, created.Pull), Warning: shortfall(created),
	}

	return opened, nil
}

// followUps links pull on the issue issueKey names and moves the issue to
// the review status, each where it applies, as pr --yes does; none where
// the branch names no Jira issue.
func (t tools) followUps(ctx context.Context, issueKey jira.Key, pull forge.PullRequest) []followUp {
	followUps := []followUp{}
	if issueKey == "" {
		return followUps
	}

	if t.deps.Jira.LinkPullRequest != nil {
		err := t.deps.Jira.LinkPullRequest(ctx, issueKey, pull.URL, pull.Title)
		followUps = append(followUps, followUp{Action: api.FollowUpActionLink, IssueKey: string(issueKey), Done: err == nil})
	}

	move, offered := loop.ReviewTransition(ctx, t.deps.Jira.Transitions, issueKey, t.deps.Config.Jira.ReviewStatus)
	if offered {
		err := t.deps.Jira.Transition(ctx, issueKey, move, nil)
		followUps = append(followUps, followUp{
			Action: api.FollowUpActionTransition, IssueKey: string(issueKey), Status: move.ToStatus, Done: err == nil,
		})
	}

	return followUps
}

// shortfall is what of a pull request could not be added once it opened,
// its reviewers, assignees or labels, or "" where all of it was.
func shortfall(created forge.Created) string {
	if created.Shortfall == nil {
		return ""
	}

	return report.FaultDetail(created.Shortfall)
}

// pushClause is what a pull request's open says of branch's push: nothing
// where its remote has it already.
func pushClause(branch gitrepo.Branch) string {
	if branch.Pushed() {
		return ""
	}

	return "push " + branch.Name + ", then "
}

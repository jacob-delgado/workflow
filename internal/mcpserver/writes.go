// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/tier"
)

var (
	// errBlank is a write asked with a value it needs left blank.
	errBlank = fmt.Errorf("%w: a value the write needs is blank", errRefused)
	// errNoWorklog is logged work asked of an issue no worklog is kept for
	// here: a forge issue, or any issue where the forge is the tracker.
	errNoWorklog = fmt.Errorf("%w: only a Jira issue keeps a worklog", errRefused)
)

// saidField names the field a write says what it did in, which names what
// the tracker or the repository holds.
const saidField = "said"

// writeAnswer is what a write did, or under --dry-run would do.
type writeAnswer struct {
	Done      bool     `json:"done"`
	Said      string   `json:"said"`
	Untrusted []string `json:"untrusted"`
}

// startInput is what branch_start is asked.
type startInput struct {
	Key   string `json:"key"             jsonschema:"the issue to start work on"`
	Fetch bool   `json:"fetch,omitempty" jsonschema:"fetch the base remote first, to start from what it holds now"`
}

var _ subjected = startInput{}

// commentInput is what issue_comment is asked.
type commentInput struct {
	Key  string `json:"key"  jsonschema:"the issue to comment on"`
	Text string `json:"text" jsonschema:"the comment, in Markdown"`
}

var _ subjected = commentInput{}

// statusInput is what issue_status_change is asked.
type statusInput struct {
	Key    string `json:"key"    jsonschema:"the issue to move"`
	Status string `json:"status" jsonschema:"the to_status of one of issue_status_changes' moves, not its name"`
}

var _ subjected = statusInput{}

// assignInput is what issue_assign is asked.
type assignInput struct {
	Key      string `json:"key"      jsonschema:"the issue to assign"`
	Username string `json:"username" jsonschema:"who to assign it to: a Jira username, or the forge's"`
}

var _ subjected = assignInput{}

// worklogInput is what issue_worklog is asked.
type worklogInput struct {
	Key      string `json:"key"               jsonschema:"the Jira issue to log work on"`
	Duration string `json:"duration"          jsonschema:"the time spent, in Jira's words: 2h, 30m, 1d 4h"`
	Comment  string `json:"comment,omitempty" jsonschema:"a note on the work"`
}

var _ subjected = worklogInput{}

// subject is the issue a start of work is asked for.
func (i startInput) subject() string { return i.Key }

// subject is the issue a comment is asked for.
func (i commentInput) subject() string { return i.Key }

// subject is the issue a move is asked for.
func (i statusInput) subject() string { return i.Key }

// subject is the issue an assignment is asked for.
func (i assignInput) subject() string { return i.Key }

// subject is the issue logged work is asked for.
func (i worklogInput) subject() string { return i.Key }

// offerWrites adds the writes the session's grant reaches.
func (t tools) offerWrites(server *mcp.Server) {
	offer(server, t, toolSpec{
		name: "branch_start", write: tier.CreateBranch,
		about: "Start work on an issue: create its branch, named by the convention, off the base and switch to it.",
	}, t.branchStart)
	offer(server, t, toolSpec{
		name: "issue_comment", write: tier.AddComment,
		about: "Comment on an issue, which its watchers are told of." + seenByOthers,
	}, t.issueComment)
	offer(server, t, toolSpec{
		name: "issue_status_change", write: tier.ChangeStatus,
		about: "Move an issue to a status it offers from where it stands, one that asks for no fields." + seenByOthers,
	}, t.issueStatusChange)
	offer(server, t, toolSpec{
		name: "issue_assign", write: tier.AssignIssue, about: "Assign an issue to someone, by username." + seenByOthers,
	}, t.issueAssign)
	offer(server, t, toolSpec{
		name: "issue_worklog", write: tier.LogWork, about: "Log time spent on a Jira issue, with a note." + seenByOthers,
	}, t.issueWorklog)
}

// written makes the write said says through act, which says what it did,
// under ctx, which lifetime made outlast the call; under --dry-run it says
// what it would do, and does none.
func (t tools) written(
	ctx context.Context, said string, act func(context.Context) (string, error),
) (writeAnswer, error) {
	if t.deps.DryRun {
		return writeAnswer{Said: "dry run: would " + said, Untrusted: []string{saidField}}, nil
	}

	done, err := act(ctx)
	if err != nil {
		return writeAnswer{}, err
	}

	return writeAnswer{Done: true, Said: done, Untrusted: []string{saidField}}, nil
}

// refused is err, a refusal in workflow's own words that quote what the
// tracker, the forge or git holds, as the client is told it: marked as
// quoting others, untrusted.
func refused(err error) error {
	return fmt.Errorf("%w: %s", errRefused, quoted("workflow's words, quoting the tracker, the forge or git", err.Error()))
}

// branchStart starts work on the issue input names, as workflow branch does.
func (t tools) branchStart(ctx context.Context, input startInput) (writeAnswer, error) {
	// The wiring binds every git seam where it binds one, so a repository
	// that can make a branch can list and read them too.
	git := t.deps.Git
	if git.CreateBranch == nil {
		return writeAnswer{}, errNoRepository
	}

	key, err := issueKey(input.Key)
	if err != nil {
		return writeAnswer{}, err
	}

	plan, err := loop.PlanStart(ctx, loop.StartSeams{
		Issue: t.deps.Jira.Issue, Branches: git.Branches, Branch: git.Branch, Naming: t.deps.Config.Branch.Naming(),
	}, key, loop.StartOptions{Fetch: input.Fetch})
	if errors.Is(err, loop.ErrBranchExists) {
		return writeAnswer{}, refused(err)
	}

	if err != nil {
		return writeAnswer{}, err
	}

	return t.written(ctx, startSaid(plan), func(ctx context.Context) (string, error) {
		return t.start(ctx, plan)
	})
}

// start makes the branch plan names, after fetching when it asks.
func (t tools) start(ctx context.Context, plan loop.StartPlan) (string, error) {
	var fetch func(context.Context) error
	if plan.Fetch {
		fetch = t.deps.Git.Fetch
	}

	err := loop.FetchThen(ctx, fetch, func() error { return t.deps.Git.CreateBranch(ctx, plan.Name, plan.Base) })
	if errors.Is(err, loop.ErrFetchFailed) {
		return "", refused(err)
	}

	if err != nil {
		return "", err
	}

	return "created " + plan.Name + " and switched to it", nil
}

// startSaid is what a start of work plan makes does.
func startSaid(plan loop.StartPlan) string {
	base := plan.Base
	if base == "" {
		base = "HEAD"
	}

	made := "start work on " + plan.Key + ": create " + plan.Name + " from " + base + " and switch to it"
	if plan.Fetch {
		return "fetch " + plan.Remote + ", then " + made
	}

	return made
}

// issueComment comments on the issue input names, in the markup its tracker
// stores.
func (t tools) issueComment(ctx context.Context, input commentInput) (writeAnswer, error) {
	key, err := t.writable(input.Key)
	if err != nil {
		return writeAnswer{}, err
	}

	if t.deps.Jira.Comment == nil {
		return writeAnswer{}, errNoTracker
	}

	if strings.TrimSpace(input.Text) == "" {
		return writeAnswer{}, errBlank
	}

	stored := loop.CommentMarkupOf(t.deps.Config.Jira, key).Stored(input.Text)

	return t.written(ctx, "comment on "+input.Key, func(ctx context.Context) (string, error) {
		_, err := t.deps.Jira.Comment(ctx, key, stored)

		return "commented on " + input.Key, err
	})
}

// issueStatusChange moves the issue input names to the status it names, as
// the tracker offers it from where the issue stands; a status it does not
// offer, or a move that asks for fields, is refused, naming what it does.
func (t tools) issueStatusChange(ctx context.Context, input statusInput) (writeAnswer, error) {
	key, err := t.writable(input.Key)
	if err != nil {
		return writeAnswer{}, err
	}

	// The wiring binds a tracker's moves and its move together.
	if t.deps.Jira.Transitions == nil {
		return writeAnswer{}, errNoTracker
	}

	if strings.TrimSpace(input.Status) == "" {
		return writeAnswer{}, errBlank
	}

	move, err := loop.TransitionTo(ctx, t.deps.Jira.Transitions, key, input.Status)
	if errors.Is(err, loop.ErrNoTransition) || errors.Is(err, loop.ErrNeedsFields) {
		return writeAnswer{}, refused(err)
	}

	if err != nil {
		return writeAnswer{}, err
	}

	said := "move " + input.Key + " to " + move.ToStatus + " (" + move.Name + ")"

	return t.written(ctx, said, func(ctx context.Context) (string, error) {
		return "moved " + input.Key + " to " + move.ToStatus, t.deps.Jira.Transition(ctx, key, move, nil)
	})
}

// issueAssign assigns the issue input names to the username it names.
func (t tools) issueAssign(ctx context.Context, input assignInput) (writeAnswer, error) {
	key, err := t.writable(input.Key)
	if err != nil {
		return writeAnswer{}, err
	}

	if t.deps.Jira.Assign == nil {
		return writeAnswer{}, errNoTracker
	}

	username := strings.TrimSpace(input.Username)
	if username == "" {
		return writeAnswer{}, errBlank
	}

	said := "assign " + input.Key + " to " + username

	return t.written(ctx, said, func(ctx context.Context) (string, error) {
		return "assigned " + input.Key + " to " + username, t.deps.Jira.Assign(ctx, key, username)
	})
}

// issueWorklog logs the time input names on its Jira issue.
func (t tools) issueWorklog(ctx context.Context, input worklogInput) (writeAnswer, error) {
	key, err := t.writable(input.Key)
	if err != nil {
		return writeAnswer{}, err
	}

	if t.deps.Jira.AddWorklog == nil || report.TrackerOf(key) == api.IssueTrackerForge {
		return writeAnswer{}, errNoWorklog
	}

	spent := strings.TrimSpace(input.Duration)
	if spent == "" {
		return writeAnswer{}, errBlank
	}

	return t.written(ctx, "log "+spent+" on "+input.Key, func(ctx context.Context) (string, error) {
		logged, err := t.deps.Jira.AddWorklog(ctx, key, spent, input.Comment)

		return "logged " + logged.TimeSpent + " on " + input.Key, err
	})
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package loop

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
)

// ErrBranchExists refuses starting work on an issue that already has a
// branch: that branch is switched to, not made again.
var ErrBranchExists = errors.New("a branch for this issue already exists")

// IssueOrigin is where a branch's issue was found.
type IssueOrigin int

const (
	// OriginLink is an issue the branch was linked to by hand.
	OriginLink IssueOrigin = iota + 1
	// OriginBranch is an issue the branch's name names.
	OriginBranch
	// OriginPull is an issue the branch's pull request names in its title or
	// description.
	OriginPull
)

// IssueSource is everything that can say which issue a branch is for: the
// branch's name, the issue it was linked to by hand, and its pull request,
// when there is one. Project is the Jira project a key must be in, when one is
// configured.
type IssueSource struct {
	Branch  string
	Link    string
	Pull    *forge.PullRequest
	Project string
}

// BranchIssue is the issue a branch is for, and where that was found: the
// issue it was linked to by hand, which says so on purpose; otherwise the one
// its name names, as workflow names its own branches; otherwise the one its
// pull request names, for work begun outside workflow. A link that names no
// issue is passed over rather than trusted, since it was read back from disk.
func BranchIssue(src IssueSource) (convention.IssueRef, IssueOrigin, bool) {
	if ref, known := convention.RefOf(src.Link); known {
		return ref, OriginLink, true
	}

	if ref, named := convention.IssueKey(src.Branch, src.Project); named {
		return ref, OriginBranch, true
	}

	if src.Pull == nil {
		return convention.IssueRef{}, 0, false
	}

	if ref, named := convention.IssueInText(src.Pull.Title+"\n"+src.Pull.Body, src.Project); named {
		return ref, OriginPull, true
	}

	return convention.IssueRef{}, 0, false
}

// IssueOf is the issue branch is for by its link or its name, where no pull
// request is at hand to ask.
func IssueOf(branch gitrepo.Branch, project string) (convention.IssueRef, bool) {
	ref, _, found := BranchIssue(IssueSource{Branch: branch.Name, Link: branch.IssueLink, Project: project})

	return ref, found
}

// NamedIssue is the issue a branch known only by its name is for: the one it
// was linked to, in links, or else the one its name names.
func NamedIssue(name string, links map[string]string, project string) (convention.IssueRef, bool) {
	ref, _, found := BranchIssue(IssueSource{Branch: name, Link: links[name], Project: project})

	return ref, found
}

// StartSeams are what planning a start of work on an issue reads: the issue,
// the local branches, the checked-out branch, and the convention a branch is
// named by.
type StartSeams struct {
	Issue    func(ctx context.Context, issueKey jira.Key) (jira.IssueDetail, error)
	Branches func(ctx context.Context) ([]string, error)
	Branch   func(ctx context.Context) (gitrepo.Branch, error)
	Naming   convention.BranchNaming
}

// StartOptions are how a start of work goes: after fetching the base remote,
// so the branch starts from what it holds now, and in a new worktree rather
// than the checkout it runs in.
type StartOptions struct {
	Fetch    bool
	Worktree bool
}

// StartPlan is the branch a start of work makes: its issue, its name, the
// base it starts from and the remote that base is read on, and how.
type StartPlan struct {
	StartOptions

	Key    string
	Name   string
	Base   string
	Remote string
}

// PlanStart names the issue's branch and the base it would start from,
// refusing, as ErrBranchExists, a name a branch already goes by. Only a base
// can be refreshed, so there is nothing to fetch without one; a checked-out
// branch that cannot be read starts the new one from HEAD.
func PlanStart(ctx context.Context, seams StartSeams, issueKey jira.Key, options StartOptions) (StartPlan, error) {
	detail, err := seams.Issue(ctx, issueKey)
	if err != nil {
		return StartPlan{}, fmt.Errorf("reading issue %s: %w", issueKey, err)
	}

	name := seams.Naming.Name(detail.Issue.Type, string(detail.Issue.Key), detail.Issue.Summary)

	names, err := seams.Branches(ctx)
	if err != nil {
		return StartPlan{}, err
	}

	if slices.Contains(names, name) {
		return StartPlan{}, fmt.Errorf("%w: %s; switch to it with `git switch %s`", ErrBranchExists, name, name)
	}

	current, err := seams.Branch(ctx)
	if err != nil {
		current = gitrepo.Branch{}
	}

	options.Fetch = options.Fetch && current.Base != ""

	return StartPlan{
		Key: string(detail.Issue.Key), Name: name, Base: current.Base, Remote: current.BaseRemote,
		StartOptions: options,
	}, nil
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/tier"
)

var (
	// errNoTracker is a tool that needs an issue tracker where none is set
	// up.
	errNoTracker = fmt.Errorf("%w: no issue tracker is set up; run workflow doctor", errRefused)
	// errUnknownView is a view no view of jira.views is named.
	errUnknownView = fmt.Errorf("%w: no view of jira.views goes by that name", errRefused)
)

// issueListInput is what issue_list is asked.
type issueListInput struct {
	View  string `json:"view,omitempty"  jsonschema:"a view of jira.views, by a name a refusal lists; the first if empty"`
	After string `json:"after,omitempty" jsonschema:"the next value of the page before, to list the page after it"`
}

// issueListAnswer is a page of a view's issues.
type issueListAnswer struct {
	Page      api.IssuesPage `json:"page"`
	Untrusted []string       `json:"untrusted"`
}

// issueKeyInput is a tool asked about one issue.
type issueKeyInput struct {
	Key string `json:"key" jsonschema:"the issue's key, PROJ-7, or a forge issue's number"`
}

// issueAnswer is one issue in full.
type issueAnswer struct {
	Issue     api.IssueDetail `json:"issue"`
	Untrusted []string        `json:"untrusted"`
}

// statusChangesAnswer is the status changes an issue offers from where it
// stands.
type statusChangesAnswer struct {
	Changes   []api.StatusChange `json:"changes"`
	Untrusted []string           `json:"untrusted"`
}

// offerIssueReads adds the reads of the issue tracker.
func (t tools) offerIssueReads(server *mcp.Server) {
	offer(server, t, toolSpec{
		name: "issue_list", write: tier.NoWrite,
		about: "List a page of the issues one of the configured views matches, as workflow issues --json does.",
	}, t.issueList)
	offer(server, t, toolSpec{
		name: "issue_read", write: tier.NoWrite,
		about: "Read one issue in full, with its comments oldest first, as workflow issue KEY --json does.",
	}, t.issueRead)
	offer(server, t, toolSpec{
		name: "issue_status_changes", write: tier.NoWrite,
		about: "List the status changes an issue offers from where it stands, with the fields each needs.",
	}, t.issueStatusChanges)
}

// issueList reads the page of the view input names that follows input's
// cursor, the first page for none.
func (t tools) issueList(ctx context.Context, input issueListInput) (issueListAnswer, error) {
	listed, ok := jira.ViewNamed(t.deps.Config.Jira.Views, input.View)
	if !ok {
		return issueListAnswer{}, fmt.Errorf("%w: %q; the views are %s", errUnknownView, sanitize.Line(input.View),
			viewNames(t.deps.Config.Jira.Views))
	}

	after, err := cursorOf(input.After)
	if err != nil {
		return issueListAnswer{}, err
	}

	if t.deps.Jira.SearchAfter == nil {
		return issueListAnswer{}, errNoTracker
	}

	result, err := t.deps.Jira.SearchAfter(ctx, listed.JQL, after)
	if err != nil {
		return issueListAnswer{}, err
	}

	return issueListAnswer{
		Page: report.IssuesPage(result), Untrusted: issuesPageUntrusted(),
	}, nil
}

// viewNames are the names of the views configured offers, each quoted on
// one line: the configuration's, which an agent may be told.
func viewNames(configured []config.JiraView) string {
	views := jira.Views(configured)
	names := make([]string, 0, len(views))

	for _, view := range views {
		names = append(names, strconv.Quote(sanitize.Line(view.Name)))
	}

	return strings.Join(names, ", ")
}

// issuesPageUntrusted are the fields of a page of issues that other people
// wrote.
func issuesPageUntrusted() []string {
	return []string{
		"page.issues[].key", "page.issues[].summary", "page.issues[].status", "page.issues[].type",
		"page.issues[].priority", "page.next",
	}
}

// issueRead reads the issue input names in full.
func (t tools) issueRead(ctx context.Context, input issueKeyInput) (issueAnswer, error) {
	if t.deps.Jira.Issue == nil {
		return issueAnswer{}, errNoTracker
	}

	key, err := issueKey(input.Key)
	if err != nil {
		return issueAnswer{}, err
	}

	detail, err := t.deps.Jira.Issue(ctx, key)
	if err != nil {
		return issueAnswer{}, err
	}

	return issueAnswer{
		Issue: report.IssueDetail(detail, t.browse(detail.Issue.Key)),
		Untrusted: []string{
			"issue.key", "issue.url", "issue.summary", "issue.description", "issue.status", "issue.type", "issue.priority",
			"issue.reporter", "issue.assignee", "issue.comments[].author", "issue.comments[].body",
		},
	}, nil
}

// issueStatusChanges reads the status changes the issue input names offers.
func (t tools) issueStatusChanges(ctx context.Context, input issueKeyInput) (statusChangesAnswer, error) {
	if t.deps.Jira.Transitions == nil {
		return statusChangesAnswer{}, errNoTracker
	}

	key, err := issueKey(input.Key)
	if err != nil {
		return statusChangesAnswer{}, err
	}

	moves, err := t.deps.Jira.Transitions(ctx, key)
	if err != nil {
		return statusChangesAnswer{}, err
	}

	return statusChangesAnswer{
		Changes: report.StatusChanges(moves),
		Untrusted: []string{
			"changes[].id", "changes[].name", "changes[].to_status", "changes[].fields[].id", "changes[].fields[].name",
			"changes[].fields[].options[].id", "changes[].fields[].options[].name",
		},
	}, nil
}

// errNoSuchKey is a key shaped like no issue's, refused before any tracker
// is asked.
var errNoSuchKey = fmt.Errorf("%w: the key is shaped like no issue's: give a Jira key, PROJ-7, "+
	"or a forge issue's number, 42 or #42", errRefused)

// issueKey is the key an agent gave, refused where it is shaped like no
// issue's: a key becomes part of a tracker's address, where anything else,
// "..", say, would name something other than one issue.
func issueKey(given string) (jira.Key, error) {
	if _, known := convention.RefOf(given); !known {
		return "", errNoSuchKey
	}

	return jira.Key(given), nil
}

// browse is the issue's page, or "" where the tracker gives none.
func (t tools) browse(issueKey jira.Key) string {
	if t.deps.Jira.BrowseURL == nil {
		return ""
	}

	return t.deps.Jira.BrowseURL(issueKey)
}

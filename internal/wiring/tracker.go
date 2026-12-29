// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
)

// errJiraOnly is something only a Jira issue takes, asked of a forge issue.
var errJiraOnly = errors.New("only a Jira issue takes this; a forge issue has it on its own page")

// forgeIssuesLabel names the forge's issues where a list says it could not
// read them.
const forgeIssuesLabel = "the forge's issues"

// combinedTracker is Jira and the repository's forge issues as one tracker:
// the forge's issues lead the first view's list, and every key goes to the
// tracker its shape names, so a forge number never reaches Jira, which would
// read it as the id of an unrelated issue.
//
// The first view's JQL and whether the forge joins in are read here, once; a
// Settings save that changes either applies after a restart or a directory
// switch.
func combinedTracker(settings config.Jira, jiraSide, forgeSide seams.Jira) seams.Jira {
	first := jira.Views(settings.Views)[0].JQL
	listed := &forgeRows{}
	asked := &forgeRows{}

	search := func(ctx context.Context, jql string, startAt int) (jira.SearchResult, error) {
		if jql != first {
			return jiraSide.Search(ctx, jql, startAt)
		}

		return listed.search(ctx, jiraSide.Search, forgeSide.Search, jql, startAt)
	}

	return seams.Jira{
		Search: search,
		SearchAfter: func(ctx context.Context, jql string, after jira.Cursor) (jira.SearchResult, error) {
			if !after.More() {
				return search(ctx, jql, 0)
			}

			return jiraSide.SearchAfter(ctx, jql, after)
		},
		SearchLenient: func(ctx context.Context, jql string, startAt int) (jira.SearchResult, error) {
			return asked.search(ctx, jiraSide.SearchLenient, forgeSide.Search, jql, startAt)
		},
		Issue:       byTracker(jiraSide.Issue, forgeSide.Issue),
		Transitions: byTracker(jiraSide.Transitions, forgeSide.Transitions),
		Transition: func(ctx context.Context, issueKey jira.Key, to jira.Transition, values []jira.FieldValue) error {
			return pick(issueKey, jiraSide.Transition, forgeSide.Transition)(ctx, issueKey, to, values)
		},
		Comment: func(ctx context.Context, issueKey jira.Key, text string) (jira.Comment, error) {
			return pick(issueKey, jiraSide.Comment, forgeSide.Comment)(ctx, issueKey, text)
		},
		Assign: func(ctx context.Context, issueKey jira.Key, assignee string) error {
			return pick(issueKey, jiraSide.Assign, forgeSide.Assign)(ctx, issueKey, assignee)
		},
		AddWorklog: func(ctx context.Context, issueKey jira.Key, timeSpent, comment string) (jira.Worklog, error) {
			return jiraOnly(issueKey, func() (jira.Worklog, error) {
				return jiraSide.AddWorklog(ctx, issueKey, timeSpent, comment)
			})
		},
		LinkPullRequest: func(ctx context.Context, issueKey jira.Key, pullURL, title string) error {
			_, err := jiraOnly(issueKey, func() (struct{}, error) {
				return struct{}{}, jiraSide.LinkPullRequest(ctx, issueKey, pullURL, title)
			})

			return err
		},
		LinkedPages: byTracker(jiraSide.LinkedPages, forgeSide.LinkedPages),
		BrowseURL: func(issueKey jira.Key) string {
			return pick(issueKey, jiraSide.BrowseURL, forgeSide.BrowseURL)(issueKey)
		},
		Activity: jiraSide.Activity,
	}
}

// isForgeKey reports a key shaped like a forge issue number.
func isForgeKey(issueKey jira.Key) bool {
	ref, known := convention.RefOf(string(issueKey))

	return known && ref.Tracker == convention.TrackerForge
}

// pick is onForge for a forge issue's key and onJira for any other.
func pick[F any](issueKey jira.Key, onJira, onForge F) F {
	if isForgeKey(issueKey) {
		return onForge
	}

	return onJira
}

// byTracker is a one-key read that goes to the tracker the key belongs to.
func byTracker[T any](
	onJira, onForge func(context.Context, jira.Key) (T, error),
) func(context.Context, jira.Key) (T, error) {
	return func(ctx context.Context, issueKey jira.Key) (T, error) {
		return pick(issueKey, onJira, onForge)(ctx, issueKey)
	}
}

// jiraOnly runs ask for a Jira issue, and refuses a forge issue's key without
// asking anything.
func jiraOnly[T any](issueKey jira.Key, ask func() (T, error)) (T, error) {
	if isForgeKey(issueKey) {
		var none T

		return none, fmt.Errorf("%w: %s", errJiraOnly, issueKey)
	}

	return ask()
}

// forgeRows remembers how many forge issues led the first page asked last,
// so a later page asked by its offset asks Jira for its own rows from where
// its share of the list left off. A page asked after a cursor needs no count,
// the cursor carrying Jira's own offset (SearchAfter); the terminal's Issues
// list and the key check's walk (loop.AssignedKeys) still page by offset.
//
// The count is that of the first page asked last that answered, whoever asked
// it, and zero after such a page whose forge read failed; in the terminal, the
// first view's first page is read by its list alone, so the count is that
// list's.
type forgeRows struct {
	lock sync.Mutex
	rows rowCount
}

// rowCount is the forge rows of the first page asked last that answered:
// asked numbers each first page as it is asked, and heard is the number of
// the one whose count is held, so a first page answering after one asked
// later leaves that later page's count.
type rowCount struct {
	asked, heard, count int
}

// ask is c with one more first page asked, and that page's number.
func (c rowCount) ask() (rowCount, int) {
	c.asked++

	return c, c.asked
}

// counted is c holding rows, the forge rows of the first page numbered ask,
// unless a page asked after it has answered already.
func (c rowCount) counted(ask, rows int) rowCount {
	if ask > c.heard {
		c.heard, c.count = ask, rows
	}

	return c
}

// search is one page of a list the forge's issues join, asked under ctx: the
// forge's issues ahead of Jira's first page, and Jira's own rows after it. A
// forge that cannot be read leaves Jira's list, naming the forge
// unavailable; a Jira that cannot be read fails the list, as it always has.
// A first page whose ctx ended leaves the count every later page reads as it
// was: its forge list was cut short by a page that left, not found empty.
func (f *forgeRows) search(
	ctx context.Context, jiraSearch, forgeList func(context.Context, string, int) (jira.SearchResult, error),
	jql string, startAt int,
) (jira.SearchResult, error) {
	if startAt > 0 {
		return f.laterPage(ctx, jiraSearch, jql, startAt)
	}

	ask := f.numbered()

	page, err := jiraSearch(ctx, jql, 0)
	if err != nil {
		return jira.SearchResult{}, err
	}

	forge, forgeErr := forgeList(ctx, "", 0)
	if forgeErr != nil {
		forge = jira.SearchResult{Unavailable: []string{forgeIssuesLabel}}
	}

	if ctx.Err() == nil {
		f.heard(ask, len(forge.Issues))
	}

	return jira.SearchResult{
		Issues: append(forge.Issues, page.Issues...), Total: page.Total + len(forge.Issues),
		Unavailable: forge.Unavailable, Next: page.Next,
	}, nil
}

// laterPage is Jira's page past the forge rows the first page led with,
// asked under ctx.
func (f *forgeRows) laterPage(
	ctx context.Context, jiraSearch func(context.Context, string, int) (jira.SearchResult, error), jql string,
	startAt int,
) (jira.SearchResult, error) {
	f.lock.Lock()
	count := f.rows.count
	f.lock.Unlock()

	page, err := jiraSearch(ctx, jql, max(0, startAt-count))
	if err != nil {
		return jira.SearchResult{}, err
	}

	page.Total += count

	return page, nil
}

// numbered is the number of a first page asked now.
func (f *forgeRows) numbered() int {
	f.lock.Lock()
	defer f.lock.Unlock()

	var ask int

	f.rows, ask = f.rows.ask()

	return ask
}

// heard holds rows, the forge rows the first page numbered ask led with.
func (f *forgeRows) heard(ask, rows int) {
	f.lock.Lock()
	defer f.lock.Unlock()

	f.rows = f.rows.counted(ask, rows)
}

// cacheableRows is the part of a list the issue cache may keep, and whether
// there is a list to keep at all: a list that was all forge issues leaves
// nothing, which is not the same as a view seen empty, and is neither written
// nor read back as one.
func cacheableRows(issues []jira.Issue) ([]jira.Issue, bool) {
	rows := jiraRows(issues)

	return rows, len(rows) > 0 || len(issues) == 0
}

// jiraRows is a list without the forge's issues. The issue cache is keyed by
// the Jira instance and the view, and a forge issue's number means an issue
// only within its repository, which that key does not hold: kept there, one
// repository's #42 would open another's list as an issue it does not have.
func jiraRows(issues []jira.Issue) []jira.Issue {
	kept := make([]jira.Issue, 0, len(issues))
	for _, issue := range issues {
		if !isForgeKey(issue.Key) {
			kept = append(kept, issue)
		}
	}

	return kept
}

// toCachedIssues reduces the tracker's issues to the store's shape, neutralizing
// terminal control in each text field so nothing hostile is written to the
// file; the category is written as Jira's own key.
func toCachedIssues(issues []jira.Issue) []store.CachedIssue {
	cached := make([]store.CachedIssue, len(issues))
	for index, issue := range issues {
		issue = flattened(issue)
		cached[index] = store.CachedIssue{
			Key: string(issue.Key), Summary: issue.Summary, Status: issue.Status,
			StatusCategory: issue.StatusCategory.Word(), Type: issue.Type, Priority: issue.Priority,
		}
	}

	return cached
}

// flattened is issue with each of its fields on one line, as every list
// shows it a row a field: a summary, a status, a type or a priority anyone who
// can edit an issue writes is answered with no line break, or control, to
// draw a row of its own.
func flattened(issue jira.Issue) jira.Issue {
	issue.Key = jira.Key(sanitize.Line(string(issue.Key)))
	issue.Summary, issue.Status = sanitize.Line(issue.Summary), sanitize.Line(issue.Status)
	issue.Type, issue.Priority = sanitize.Line(issue.Type), sanitize.Line(issue.Priority)

	return issue
}

// flatPage is the page a search answered, each issue flattened, and its
// error.
func flatPage(result jira.SearchResult, err error) (jira.SearchResult, error) {
	for index, issue := range result.Issues {
		result.Issues[index] = flattened(issue)
	}

	return result, err
}

// flatDetail is the issue a read answered with each field shown on one line
// flattened, its people's names, the issues it relates to and how, and its
// comments' authors, and its error. Its description and each comment's body
// keep their lines, as the detail shows them.
func flatDetail(detail jira.IssueDetail, err error) (jira.IssueDetail, error) {
	detail.Issue = flattened(detail.Issue)
	detail.Reporter, detail.Assignee = sanitize.Line(detail.Reporter), sanitize.Line(detail.Assignee)
	detail.Labels, detail.Components = flatNames(detail.Labels), flatNames(detail.Components)
	detail.FixVersions, detail.Parent = flatNames(detail.FixVersions), flatLinked(detail.Parent)

	for index, subtask := range detail.Subtasks {
		detail.Subtasks[index] = flatLinked(subtask)
	}

	for index, link := range detail.IssueLinks {
		detail.IssueLinks[index] = jira.IssueLink{Relation: sanitize.Line(link.Relation), Issue: flatLinked(link.Issue)}
	}

	for index, comment := range detail.Comments {
		detail.Comments[index].Author = sanitize.Line(comment.Author)
	}

	return detail, err
}

// flatLinked is issue, related to another, with each field on one line.
func flatLinked(issue jira.LinkedIssue) jira.LinkedIssue {
	return jira.LinkedIssue{
		Key: sanitize.Line(issue.Key), Summary: sanitize.Line(issue.Summary), Status: sanitize.Line(issue.Status),
	}
}

// flatNames is names, each on one line.
func flatNames(names []string) []string {
	for index, name := range names {
		names[index] = sanitize.Line(name)
	}

	return names
}

// flatMoves is the moves an issue offers, each named, and the status it
// leads to, on one line, and its error.
func flatMoves(moves []jira.Transition, err error) ([]jira.Transition, error) {
	for index, move := range moves {
		moves[index].Name, moves[index].ToStatus = sanitize.Line(move.Name), sanitize.Line(move.ToStatus)
	}

	return moves, err
}

// fromCachedIssues rebuilds the tracker's issues from the store, sanitizing each
// text field again: the store is a file on disk, so what it reads back is
// untrusted and must not reach the terminal as a control sequence. The category
// is parsed, so a key the file does not hold reads as unknown.
func fromCachedIssues(cached []store.CachedIssue) []jira.Issue {
	issues := make([]jira.Issue, len(cached))
	for index, issue := range cached {
		issues[index] = jira.Issue{
			Key: jira.Key(sanitize.Line(issue.Key)), Summary: sanitize.Line(issue.Summary),
			Status: sanitize.Line(issue.Status), StatusCategory: jira.ParseStatusCategory(issue.StatusCategory),
			Type: sanitize.Line(issue.Type), Priority: sanitize.Line(issue.Priority),
		}
	}

	return issues
}

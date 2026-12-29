// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// issueKey is the issue the tests read, of the project writes are given.
const (
	issueKey jira.Key = "PROJ-7"
	project  string   = "PROJ"
)

// browseBase is where the fake tracker's issues are browsed.
const browseBase = "https://jira.example.com/browse/"

// tagged is "do this" in Unicode's tag characters, which no one sees.
const tagged = "\U000E0064\U000E006F\U000E0020\U000E0074\U000E0068\U000E0069\U000E0073"

// errTracker is a tracker that could not be reached.
var errTracker = errors.New("dial tcp jira.internal.example:443: connection refused")

// issueDetail is PROJ-7 in full, its description hiding tagged text.
func issueDetail() jira.IssueDetail {
	return jira.IssueDetail{
		Issue: jira.Issue{
			Key: issueKey, Summary: "Redact tokens", Status: "To Do", StatusCategory: jira.CategoryNew, Type: "Story",
		},
		Reporter: "Ana", Assignee: "Bo", Description: "Redact them" + tagged + ".",
		Comments:     []jira.Comment{{Author: "Bo", Body: onIt, Created: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}},
		CommentTotal: 1,
	}
}

// trackerSeams answer every read of PROJ-7, and list it alone.
func trackerSeams() seams.Jira {
	return seams.Jira{
		Issue: func(context.Context, jira.Key) (jira.IssueDetail, error) { return issueDetail(), nil },
		SearchAfter: func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
			return jira.SearchResult{Issues: []jira.Issue{issueDetail().Issue}, Total: 1}, nil
		},
		Transitions: func(context.Context, jira.Key) ([]jira.Transition, error) {
			return []jira.Transition{{ID: "21", Name: "Start", ToStatus: "In Progress"}}, nil
		},
		BrowseURL: func(key jira.Key) string { return browseBase + string(key) },
	}
}

func TestMCPIssueAnswersInTheReportShape(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))
	detail := issueDetail()
	detail.Description = "Redact them\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD."

	// Act
	result := call(t, session, toolIssueRead, map[string]any{keyArg: string(issueKey)})

	// Assert
	answer := structured[struct {
		Issue api.IssueDetail `json:"issue"`
	}](t, result)
	want := report.IssueDetail(detail, browseBase+string(issueKey))

	if answer.Issue.Key != want.Key || answer.Issue.URL != want.URL || answer.Issue.Summary != want.Summary ||
		len(answer.Issue.Comments) != 1 || answer.Issue.Comments[0].Body != onIt {
		t.Errorf("issue_read = %+v (failure %q), want %+v", answer.Issue, failure(result), want)
	}
}

func TestMCPMarksTheIssuesThirdPartyTextUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))

	// Act
	result := call(t, session, toolIssueRead, map[string]any{keyArg: string(issueKey)})

	// Assert
	answer := structured[struct {
		Issue     api.IssueDetail `json:"issue"`
		Untrusted []string        `json:"untrusted"`
	}](t, result)

	description := answer.Issue.Description
	if strings.ContainsRune(description, '\U000E0064') || !strings.Contains(description, "\uFFFD") {
		t.Errorf("description = %q, want its tag characters replaced", description)
	}

	for _, field := range []string{
		"issue.summary", "issue.description", "issue.comments[].body", "issue.type", "issue.priority",
	} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

func TestMCPIssueWithNoPageToBrowseHasNoURL(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := trackerSeams()
	tracker.BrowseURL = nil
	session := serve(t, readDeps(tracker))

	// Act
	result := call(t, session, toolIssueRead, map[string]any{keyArg: string(issueKey)})

	// Assert
	answer := structured[struct {
		Issue api.IssueDetail `json:"issue"`
	}](t, result)

	if answer.Issue.Key != string(issueKey) || answer.Issue.URL != "" {
		t.Errorf("issue_read = %+v (failure %q), want PROJ-7 with no page", answer.Issue, failure(result))
	}
}

func TestMCPIssueListListsAViewsPage(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))

	// Act
	result := call(t, session, toolIssueList, map[string]any{})

	// Assert
	answer := structured[struct {
		Page api.IssuesPage `json:"page"`
	}](t, result)

	if len(answer.Page.Issues) != 1 || answer.Page.Issues[0].Key != string(issueKey) || answer.Page.Total != 1 {
		t.Errorf("issue_list = %+v (failure %q), want PROJ-7 alone", answer.Page, failure(result))
	}
}

func TestMCPIssueListMarksTheIssuesThirdPartyTextUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))

	// Act
	result := call(t, session, toolIssueList, map[string]any{})

	// Assert
	answer := structured[struct {
		Untrusted []string `json:"untrusted"`
	}](t, result)

	for _, field := range []string{
		"page.issues[].summary", "page.issues[].status", "page.issues[].type", "page.issues[].priority",
	} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

func TestMCPLeavesTheAnswerItWasHandedAsItWas(t *testing.T) {
	t.Parallel()

	// Arrange
	held := []string{"Forge issues" + tagged}
	tracker := trackerSeams()
	tracker.SearchAfter = func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
		return jira.SearchResult{Unavailable: held}, nil
	}
	session := serve(t, readDeps(tracker))

	// Act
	result := call(t, session, toolIssueList, map[string]any{})

	// Assert
	answer := structured[struct {
		Page api.IssuesPage `json:"page"`
	}](t, result)

	if held[0] != "Forge issues"+tagged || len(answer.Page.Unavailable) != 1 ||
		strings.Contains(answer.Page.Unavailable[0], tagged) {
		t.Errorf("the seam's answer = %q, the tool's %q (failure %q); want the seam's kept, the tool's replaced",
			held, answer.Page.Unavailable, failure(result))
	}
}

func TestMCPIssueListReadsThePageAfterTheCursorGiven(t *testing.T) {
	t.Parallel()

	// Arrange
	var asked jira.Cursor

	tracker := trackerSeams()
	tracker.SearchAfter = func(_ context.Context, _ string, after jira.Cursor) (jira.SearchResult, error) {
		asked = after

		return jira.SearchResult{}, nil
	}
	session := serve(t, readDeps(tracker))
	cursor := jira.Cursor{After: issueKey, At: 49}.String()

	// Act
	result := call(t, session, toolIssueList, map[string]any{afterArg: cursor})

	// Assert
	if failure(result) != "" || asked.String() != cursor {
		t.Errorf("asked after %q (failure %q), want %q", asked.String(), failure(result), cursor)
	}
}

func TestMCPIssueListRefusesAViewNotConfigured(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))

	// Act
	result := call(t, session, toolIssueList, map[string]any{"view": "Nowhere"})

	// Assert
	if !strings.Contains(failure(result), "no view of jira.views goes by that name") {
		t.Errorf("issue_list of an unknown view failed %q, want it named unknown", failure(result))
	}
}

func TestMCPIssueListNamesTheViewsItKnowsWhenOneIsUnknown(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := readDeps(trackerSeams())
	deps.Config.Jira.Views = []config.JiraView{
		{Name: "Mine", JQL: "assignee = currentUser()"}, {Name: "Team board", JQL: "project = PROJ"},
	}
	session := serve(t, deps)

	// Act
	result := call(t, session, toolIssueList, map[string]any{"view": "Nowhere"})

	// Assert
	if said := failure(result); !strings.Contains(said, `"Mine"`) || !strings.Contains(said, `"Team board"`) {
		t.Errorf("issue_list of an unknown view failed %q, want it to name Mine and Team board", said)
	}
}

func TestMCPIssueListRefusesACursorItNeverGave(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))

	// Act
	result := call(t, session, toolIssueList, map[string]any{afterArg: "not a cursor"})

	// Assert
	if !strings.Contains(failure(result), "after") {
		t.Errorf("issue_list after a bad cursor failed %q, want the cursor refused", failure(result))
	}
}

func TestMCPIssueStatusChangesListsWhatTheIssueOffers(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(trackerSeams()))

	// Act
	result := call(t, session, toolStatusChanges, map[string]any{keyArg: string(issueKey)})

	// Assert
	answer := structured[struct {
		Changes []api.StatusChange `json:"changes"`
	}](t, result)

	if len(answer.Changes) != 1 || answer.Changes[0].ToStatus != "In Progress" {
		t.Errorf("issue_status_changes = %+v (failure %q), want Start to In Progress", answer.Changes, failure(result))
	}
}

func TestMCPWithNoTrackerSaysSo(t *testing.T) {
	t.Parallel()

	cases := map[string]map[string]any{
		toolIssueList:     {},
		toolIssueRead:     {keyArg: string(issueKey)},
		toolStatusChanges: {keyArg: string(issueKey)},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			session := serve(t, readDeps(seams.Jira{}))

			// Act
			result := call(t, session, name, args)

			// Assert
			if !strings.Contains(failure(result), "no issue tracker is set up") {
				t.Errorf("%s with no tracker failed %q, want it to say none is set up", name, failure(result))
			}
		})
	}
}

func TestMCPATrackerThatFailsIsToldWithoutItsAddress(t *testing.T) {
	t.Parallel()

	cases := map[string]map[string]any{
		toolIssueList:     {},
		toolIssueRead:     {keyArg: string(issueKey)},
		toolStatusChanges: {keyArg: string(issueKey)},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			failing := seams.Jira{
				Issue:       func(context.Context, jira.Key) (jira.IssueDetail, error) { return jira.IssueDetail{}, errTracker },
				Transitions: func(context.Context, jira.Key) ([]jira.Transition, error) { return nil, errTracker },
				SearchAfter: func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
					return jira.SearchResult{}, errTracker
				},
			}
			session := serve(t, readDeps(failing))

			// Act
			result := call(t, session, name, args)

			// Assert
			told := failure(result)
			if told == "" || strings.Contains(told, "jira.internal.example") {
				t.Errorf("%s failed %q, want a failure that names no host", name, told)
			}
		})
	}
}

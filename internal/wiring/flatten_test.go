// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// brokenIssue is an issue whose one-line fields each hold a line break, as
// anyone who can edit an issue can write them, shaped as a row of its own.
const brokenIssue = `{"key":"PROJ-7","fields":{"summary":"a\nFAKE-1 b","status":{"name":"Open\nDone",` +
	`"statusCategory":{"key":"new"}},"issuetype":{"name":"Bug\nTask"},"priority":{"name":"High\nLow"},` +
	`"reporter":{"displayName":"Ana\nBen"},"assignee":{"displayName":"Cy\nDee"},` +
	`"description":"line one\nline two","comment":{"total":1,"comments":[{"author":{"displayName":"Eve\nFay"},` +
	`"body":"first\nsecond","created":"2026-12-28T10:00:00.000+0000"}]},` +
	`"issuelinks":[{"type":{"inward":"is blocked\nby","outward":"blocks\nall"},` +
	`"outwardIssue":{"key":"PROJ-8","fields":{"summary":"other\nrow","status":{"name":"Open"}}}}]}}`

// brokenJira is the tracker over a Jira answering every search with
// brokenIssue, reading it with it, and offering a move named across lines.
func brokenJira(t *testing.T) seams.Jira {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")

		switch {
		case strings.HasSuffix(request.URL.Path, "/search"):
			_, _ = writer.Write([]byte(`{"total":1,"issues":[` + brokenIssue + `]}`))
		case strings.HasSuffix(request.URL.Path, "/transitions"):
			_, _ = writer.Write([]byte(`{"transitions":[{"id":"31","name":"Start\nnow",` +
				`"to":{"name":"In\nProgress","statusCategory":{"key":"indeterminate"}}}]}`))
		default:
			_, _ = writer.Write([]byte(brokenIssue))
		}
	}))
	t.Cleanup(server.Close)

	cfg := config.Default()
	cfg.Jira = config.Jira{BaseURL: server.URL, Token: jiraToken, User: ""}

	return wired(t, cfg, onOrigin(t.TempDir(), ""), nil).Jira
}

// oneLine reports whether none of fields holds a line break.
func oneLine(fields ...string) bool {
	return !strings.ContainsAny(strings.Join(fields, ""), "\r\n")
}

func TestEverySearchAnswersEachIssueOnOneLine(t *testing.T) {
	t.Parallel()

	searches := map[string]func(seams.Jira) (jira.SearchResult, error){
		"a search": func(tracker seams.Jira) (jira.SearchResult, error) {
			return tracker.Search(t.Context(), "project = PROJ", 0)
		},
		"a lenient search": func(tracker seams.Jira) (jira.SearchResult, error) {
			return tracker.SearchLenient(t.Context(), "key in (PROJ-7)", 0)
		},
		"a page": func(tracker seams.Jira) (jira.SearchResult, error) {
			return tracker.SearchAfter(t.Context(), "project = PROJ", jira.Cursor{})
		},
	}

	for name, search := range searches {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			tracker := brokenJira(t)

			// Act
			result, err := search(tracker)

			// Assert
			if err != nil || len(result.Issues) != 1 {
				t.Fatalf("%s = %+v, %v; want one issue", name, result, err)
			}

			issue := result.Issues[0]
			if !oneLine(string(issue.Key), issue.Summary, issue.Status, issue.Type, issue.Priority) {
				t.Errorf("%s answered %+v, want each field on one line", name, issue)
			}
		})
	}
}

func TestAnIssueReadKeepsItsOneLineFieldsOnOneLineAndItsTextWhole(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := brokenJira(t)

	// Act
	detail, err := tracker.Issue(t.Context(), "PROJ-7")

	// Assert
	if err != nil || len(detail.Comments) != 1 || len(detail.IssueLinks) != 1 {
		t.Fatalf("Issue = %+v, %v; want the issue with its comment and link", detail, err)
	}

	link := detail.IssueLinks[0]
	if !oneLine(detail.Issue.Summary, detail.Issue.Status, detail.Reporter, detail.Assignee,
		detail.Comments[0].Author, link.Relation, link.Issue.Summary) {
		t.Errorf("Issue answered %+v, want each one-line field on one line", detail)
	}

	if detail.Description != "line one\nline two" || detail.Comments[0].Body != "first\nsecond" {
		t.Errorf("description %q, comment %q; want each kept across its lines", detail.Description,
			detail.Comments[0].Body)
	}
}

func TestTheMovesAnIssueOffersAreNamedOnOneLine(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := brokenJira(t)

	// Act
	moves, err := tracker.Transitions(t.Context(), "PROJ-7")

	// Assert
	if err != nil || len(moves) != 1 || !oneLine(moves[0].Name, moves[0].ToStatus) {
		t.Errorf("Transitions = %+v, %v; want one move named on one line", moves, err)
	}
}

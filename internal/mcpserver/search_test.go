// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// jqlArg is the argument jira_search takes its query in, and badProject
// Jira's reason for refusing a query naming no project it has.
const (
	jqlArg       = "jql"
	badProject   = "The value 'NOPE' does not exist for the field 'project'."
	projectQuery = "project = PROJ"
)

// jiraDeps are readDeps with Jira configured, as jira_search needs.
func jiraDeps(tracker seams.Jira) mcpserver.Deps {
	cfg := config.Default()
	cfg.Jira.BaseURL = "https://jira.example.com"

	return mcpserver.Deps{Jira: tracker, Config: cfg, Grant: tier.Read, Version: testName}
}

// searched records each query and cursor a search was asked, answering a
// page that names the issue after it.
type searched struct {
	queries []string
	afters  []jira.Cursor
}

// seams is trackerSeams with SearchAfter recording into s.
func (s *searched) seams() seams.Jira {
	tracker := trackerSeams()
	tracker.SearchAfter = func(_ context.Context, jql string, after jira.Cursor) (jira.SearchResult, error) {
		s.queries, s.afters = append(s.queries, jql), append(s.afters, after)

		return jira.SearchResult{
			Issues: []jira.Issue{issueDetail().Issue}, Total: 120, Next: jira.Cursor{After: issueKey, At: 49},
		}, nil
	}

	return tracker
}

func TestJiraSearchRefusesJQLPastTheCapOnceWrittenIntoTheAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := &searched{}
	session := serve(t, jiraDeps(asked.seams()))
	long := // 1032 characters, past 6000 bytes once escaped into the address, é six each
		"summary ~ \"" + strings.Repeat("\u00e9", 1020) + "\""

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: long})

	// Assert
	if !strings.Contains(failure(result), "bytes") || len(asked.queries) != 0 {
		t.Errorf("jira_search of %d characters failed %q, Jira asked %d times; want it refused unasked",
			len([]rune(long)), failure(result), len(asked.queries))
	}
}

func TestJiraSearchAsksALongQueryThatFitsTheAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := &searched{}
	session := serve(t, jiraDeps(asked.seams()))
	long := "summary ~ \"" + strings.Repeat("x", 2500) + "\""

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: long})

	// Assert
	if failure(result) != "" || len(asked.queries) != 1 {
		t.Errorf("jira_search of %d characters failed %q, Jira asked %d times; want it asked",
			len(long), failure(result), len(asked.queries))
	}
}

func TestJiraSearchMarksTheIssuesThirdPartyTextUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, jiraDeps((&searched{}).seams()))

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: projectQuery})

	// Assert
	answer := structured[struct {
		Untrusted []string `json:"untrusted"`
	}](t, result)

	for _, field := range []string{"page.issues[].summary", "page.issues[].type", "page.issues[].priority"} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

func TestJiraSearchPagesByTheCursorItGave(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := &searched{}
	session := serve(t, jiraDeps(asked.seams()))
	query := "assignee = currentUser() ORDER BY updated DESC"
	first := structured[struct {
		Page api.IssuesPage `json:"page"`
	}](t, call(t, session, "jira_search", map[string]any{jqlArg: query}))

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: query, afterArg: first.Page.Next})

	// Assert
	if failure(result) != "" || len(asked.afters) != 2 || asked.afters[1].String() != first.Page.Next ||
		asked.queries[1] != query {
		t.Errorf("searched %v after %v (failure %q), want the same query after %q",
			asked.queries, asked.afters, failure(result), first.Page.Next)
	}
}

func TestJiraSearchSaysJirasReasonForABadQuery(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := trackerSeams()
	tracker.SearchAfter = func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
		return jira.SearchResult{}, fmt.Errorf("%w: %s", jira.ErrRejected, badProject)
	}
	session := serve(t, jiraDeps(tracker))

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: "project = NOPE"})

	// Assert
	if _, reason, marked := strings.Cut(failure(result), "Jira's words, untrusted"); !marked ||
		!strings.Contains(reason, badProject) {
		t.Errorf("jira_search of a bad query failed %q, want Jira's reason, marked untrusted", failure(result))
	}
}

func TestJiraSearchRefusesABlankQuery(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := &searched{}
	session := serve(t, jiraDeps(asked.seams()))

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: "   "})

	// Assert
	if !strings.Contains(failure(result), "blank") || len(asked.queries) != 0 {
		t.Errorf("jira_search of a blank query failed %q, Jira asked %d times; want it refused unasked",
			failure(result), len(asked.queries))
	}
}

func TestJiraSearchRefusesACursorItNeverGave(t *testing.T) {
	t.Parallel()

	// Arrange
	asked := &searched{}
	session := serve(t, jiraDeps(asked.seams()))

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: projectQuery, afterArg: "nowhere"})

	// Assert
	if !strings.Contains(failure(result), "after") || len(asked.queries) != 0 {
		t.Errorf("jira_search after a bad cursor failed %q, Jira asked %d times; want it refused unasked",
			failure(result), len(asked.queries))
	}
}

func TestJiraSearchThatFailsOtherwiseIsToldWithoutItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := trackerSeams()
	tracker.SearchAfter = func(context.Context, string, jira.Cursor) (jira.SearchResult, error) {
		return jira.SearchResult{}, errTracker
	}
	session := serve(t, jiraDeps(tracker))

	// Act
	result := call(t, session, "jira_search", map[string]any{jqlArg: projectQuery})

	// Assert
	if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
		t.Errorf("jira_search failed %q, want a failure that names no host", told)
	}
}

func TestJiraSearchIsAbsentWhereTheForgeIsTheTracker(t *testing.T) {
	t.Parallel()

	// Act
	offered := toolNames(t, serve(t, readDeps(trackerSeams())))

	// Assert
	if _, found := offered["jira_search"]; found {
		t.Error("jira_search is offered with no Jira configured, want it absent")
	}
}

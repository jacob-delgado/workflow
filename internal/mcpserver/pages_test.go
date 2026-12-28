// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// linkedPage is a page on an issue, as issue_pages answers it.
type linkedPage struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Summary string `json:"summary"`
	PageID  string `json:"page_id"`
}

// pagesAnswer is issue_pages' answer.
type pagesAnswer struct {
	Pages     []linkedPage `json:"pages"`
	Links     []linkedPage `json:"links"`
	Untrusted []string     `json:"untrusted"`
}

// linkingSeams are trackerSeams whose issue links a Confluence page, its
// title hiding tagged text, and a web page.
func linkingSeams() seams.Jira {
	tracker := trackerSeams()
	tracker.LinkedPages = func(context.Context, jira.Key) ([]jira.RemoteLink, error) {
		return []jira.RemoteLink{
			{
				Kind: jira.LinkConfluencePage, Title: "Login design" + tagged, Summary: "How sign-in works",
				URL: "https://wiki.example.com/pages/viewpage.action?pageId=983041", PageID: "983041",
			},
			{Kind: jira.LinkWeb, Title: "Incident 7", URL: "https://status.example.com/incident/7"},
		}, nil
	}

	return tracker
}

func TestIssuePagesMarksTitlesAndURLsUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(linkingSeams()))

	// Act
	result := call(t, session, "issue_pages", map[string]any{keyArg: string(issueKey)})

	// Assert
	answer := structured[pagesAnswer](t, result)

	if len(answer.Pages) != 1 || answer.Pages[0].PageID != "983041" ||
		strings.ContainsRune(answer.Pages[0].Title, '\U000E0064') {
		t.Errorf("pages = %+v (failure %q), want the design page, its tag characters replaced",
			answer.Pages, failure(result))
	}

	for _, field := range []string{"pages[].title", "pages[].url", "pages[].page_id", "links[].title", "links[].url"} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

func TestIssuePagesTellsAPageFromAWebLink(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(linkingSeams()))

	// Act
	result := call(t, session, "issue_pages", map[string]any{keyArg: string(issueKey)})

	// Assert
	answer := structured[pagesAnswer](t, result)

	if len(answer.Links) != 1 || answer.Links[0].Title != "Incident 7" || answer.Links[0].PageID != "" {
		t.Errorf("links = %+v (failure %q), want the incident alone", answer.Links, failure(result))
	}
}

func TestIssuePagesOfAForgeIssueIsEmpty(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := trackerSeams()
	tracker.LinkedPages = func(context.Context, jira.Key) ([]jira.RemoteLink, error) { return []jira.RemoteLink{}, nil }
	session := serve(t, readDeps(tracker))

	// Act
	result := call(t, session, "issue_pages", map[string]any{keyArg: "42"})

	// Assert
	answer := structured[pagesAnswer](t, result)

	if failure(result) != "" || answer.Pages == nil || answer.Links == nil || len(answer.Pages)+len(answer.Links) != 0 {
		t.Errorf("issue_pages(42) = %+v (failure %q), want two empty lists", answer, failure(result))
	}
}

func TestIssuePagesWithNoTrackerSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, readDeps(seams.Jira{}))

	// Act
	result := call(t, session, "issue_pages", map[string]any{keyArg: string(issueKey)})

	// Assert
	if !strings.Contains(failure(result), "no issue tracker is set up") {
		t.Errorf("issue_pages with no tracker failed %q, want it to say none is set up", failure(result))
	}
}

func TestIssuePagesThatCannotBeReadAreToldWithoutTheAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := trackerSeams()
	tracker.LinkedPages = func(context.Context, jira.Key) ([]jira.RemoteLink, error) { return nil, errTracker }
	session := serve(t, readDeps(tracker))

	// Act
	result := call(t, session, "issue_pages", map[string]any{keyArg: string(issueKey)})

	// Assert
	if told := failure(result); told == "" || strings.Contains(told, "jira.internal.example") {
		t.Errorf("issue_pages failed %q, want a failure that names no host", told)
	}
}

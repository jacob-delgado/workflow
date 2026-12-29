// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/confluence"
)

// deployQuery is the CQL the searches here ask, quotes and all.
const deployQuery = `text ~ "deploy" and space = "DOCS"`

func TestSearchAsksForTheCQLEscaped(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "search-first.json"))

	// Act
	_, err := clientOf(server).Search(t.Context(), deployQuery, confluence.Cursor{}, 10)

	// Assert
	sent := requests.all()
	if err != nil || len(sent) != 1 {
		t.Fatalf("Search = %v after %d requests, want one", err, len(sent))
	}

	query := sent[0].URL.Query()
	if sent[0].URL.Path != contextPath+"/rest/api/content/search" || query.Get("cql") != deployQuery ||
		query.Get("limit") != "10" || query.Get("expand") != "space,version" || query.Has("cursor") {
		t.Errorf("sent %s?%s, want content/search with the CQL, limit 10 and the space and version expanded",
			sent[0].URL.Path, sent[0].URL.RawQuery)
	}
}

func TestSearchClampsTheLimit(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		asked int
		want  string
	}{
		"none":      {asked: 0, want: "1"},
		"too many":  {asked: 500, want: "50"},
		"in bounds": {asked: 25, want: "25"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			server, requests := fakeConfluence(t, answering(t, http.StatusOK, "search-last.json"))

			// Act
			_, err := clientOf(server).Search(t.Context(), deployQuery, confluence.Cursor{}, tt.asked)

			// Assert
			if sent := requests.all(); err != nil || len(sent) != 1 || sent[0].URL.Query().Get("limit") != tt.want {
				t.Errorf("Search = %v, sent %v; want limit %s", err, sent, tt.want)
			}
		})
	}
}

func TestSearchGivesEachHitAsConfluenceDescribesIt(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "search-first.json"))

	// Act
	results, err := clientOf(server).Search(t.Context(), deployQuery, confluence.Cursor{}, 2)

	// Assert
	want := confluence.Hit{
		ID: "98305", Kind: confluence.KindPage, Title: "Deploy runbook", Space: docsSpace, SpaceName: "Documentation",
		WebPath: "/display/DOCS/Deploy+runbook", Version: 7,
		When: time.Date(2026, time.November, 2, 10, 15, 30, 0, time.UTC),
	}
	if err != nil || len(results.Hits) != 2 || results.Hits[0] != want ||
		results.Hits[1].Kind != confluence.KindBlogPost || results.Hits[1].Space != "~ana" {
		t.Errorf("Search = %v, %+v; want the page then the blog post, the first %+v", err, results.Hits, want)
	}
}

func TestAKindWorkflowDoesNotKnowIsOther(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "search-last.json"))

	// Act
	results, err := clientOf(server).Search(t.Context(), deployQuery, confluence.Cursor{}, 2)

	// Assert
	if err != nil || len(results.Hits) != 2 || results.Hits[0].Kind != confluence.KindAttachment ||
		results.Hits[1].Kind != confluence.KindOther || !results.Hits[1].When.IsZero() {
		t.Errorf("Search = %v, %+v; want an attachment, then other with no time", err, results.Hits)
	}
}

func TestSearchCarriesTheCursorOfThePageAfter(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "search-first.json"))
	client := clientOf(server)
	first, firstErr := client.Search(t.Context(), deployQuery, confluence.Cursor{}, 2)

	after, parseErr := confluence.ParseCursor(first.Next.String())
	if firstErr != nil || parseErr != nil || !first.More {
		t.Fatalf("the first page = %v, its cursor %q (%v); want one with a page after", firstErr, first.Next, parseErr)
	}

	// Act
	_, err := client.Search(t.Context(), deployQuery, after, 2)

	// Assert
	sent := requests.all()
	query := sent[len(sent)-1].URL.Query()

	if err != nil || query.Get("cursor") != "_f_Mg==_sa_WyJcdDk4MzExIl0=" || query.Get("next") != "true" ||
		query.Get("cql") != deployQuery {
		t.Errorf("Search = %v, sent %s; want the cursor Confluence gave, next=true and the same CQL", err,
			sent[len(sent)-1].URL.RawQuery)
	}
}

func TestSearchNeverFollowsTheNextLinkConfluenceGives(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "search-first.json"))
	client := clientOf(server)
	first, _ := client.Search(t.Context(), deployQuery, confluence.Cursor{}, 2)

	// Act
	_, err := client.Search(t.Context(), deployQuery, first.Next, 2)

	// Assert
	sent := requests.all()
	if err != nil || len(sent) != 2 || sent[1].URL.Path != contextPath+"/rest/api/content/search" ||
		strings.Contains(sent[1].URL.RawQuery, "elsewhere") {
		t.Errorf("Search = %v after %d requests, the second to %s; want it to the configured address alone",
			err, len(sent), sent[len(sent)-1].URL)
	}
}

func TestAnOlderConfluencesStartIsCarriedAsTheCursor(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "search-start.json"))
	client := clientOf(server)
	first, _ := client.Search(t.Context(), deployQuery, confluence.Cursor{}, 25)

	// Act
	_, err := client.Search(t.Context(), deployQuery, first.Next, 25)

	// Assert
	query := requests.all()[1].URL.Query()
	if err != nil || first.Next.String() != "start:25" || query.Get("start") != "25" || query.Has("cursor") {
		t.Errorf("Search = %v, cursor %q, sent %s; want start=25 carried", err, first.Next, query.Encode())
	}
}

func TestTheLastPageHasNoCursorAfterIt(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "search-last.json"))

	// Act
	results, err := clientOf(server).Search(t.Context(), deployQuery, confluence.Cursor{}, 2)

	// Assert
	if err != nil || results.More || results.Next.String() != "" {
		t.Errorf("Search = %v, more %t, next %q; want the last page", err, results.More, results.Next)
	}
}

func TestARefusedCQLCarriesConfluencesReasonMasked(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusBadRequest, refusedFixture))

	// Act
	_, err := clientOf(server).Search(t.Context(), "type = page and", confluence.Cursor{}, 2)

	// Assert
	if !errors.Is(err, confluence.ErrRejected) || !strings.Contains(err.Error(), "Could not parse cql") {
		t.Errorf("Search = %v, want ErrRejected with Confluence's reason", err)
	}
}

func TestABlankOrOverlongQueryIsRefusedUnsent(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		cql  string
		want error
	}{
		"blank":    {cql: " \t ", want: confluence.ErrBlankQuery},
		"too long": {cql: strings.Repeat(`text ~ "a" or `, 500) + `text ~ "a"`, want: confluence.ErrQueryTooLong},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			server, requests := fakeConfluence(t, answering(t, http.StatusOK, "search-last.json"))

			// Act
			_, err := clientOf(server).Search(t.Context(), tt.cql, confluence.Cursor{}, 2)

			// Assert
			if !errors.Is(err, tt.want) || len(requests.all()) != 0 {
				t.Errorf("Search = %v after %d requests, want %v and nothing sent", err, len(requests.all()), tt.want)
			}
		})
	}
}

func TestCheckQueryRefusesWhatSearchRefuses(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		cql  string
		want error
	}{
		"nothing but spaces": {cql: " \t ", want: confluence.ErrBlankQuery},
		"past the cap":       {cql: strings.Repeat(`text ~ "a" or `, 500) + `text ~ "a"`, want: confluence.ErrQueryTooLong},
		"a plain query":      {cql: `space = DOCS and text ~ "login"`, want: nil},
		"at the cap":         {cql: strings.Repeat("a", 6000), want: nil},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			err := confluence.CheckQuery(tt.cql)

			// Assert
			if !errors.Is(err, tt.want) {
				t.Errorf("CheckQuery = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestACursorWorkflowDidNotGiveIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"no kind":            "98305",
		"an unknown kind":    "page:2",
		"a negative start":   "start:-1",
		"a start in letters": "start:two",
		"a path":             "cursor:../../admin",
		"a query":            "cursor:a&limit=1000",
		"too long":           "cursor:" + strings.Repeat("a", 513),
		"an empty cursor":    "cursor:",
	}

	for name, given := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := confluence.ParseCursor(given)

			// Assert
			if !errors.Is(err, confluence.ErrBadCursor) || strings.Contains(err.Error(), "admin") {
				t.Errorf("ParseCursor(%q) = %v, want ErrBadCursor, quoting nothing", given, err)
			}
		})
	}
}

func TestNoCursorIsTheFirstPage(t *testing.T) {
	t.Parallel()

	// Act
	cursor, err := confluence.ParseCursor("")

	// Assert
	if err != nil || cursor != (confluence.Cursor{}) {
		t.Errorf("ParseCursor(\"\") = %+v, %v; want the first page", cursor, err)
	}
}

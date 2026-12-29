// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiki_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/wiki"
)

// confluenceCommand is the command every test here runs under.
const confluenceCommand = "confluence"

// wikiAt is a directory whose configuration reaches the fake Confluence
// given.
func wikiAt(t *testing.T, fake *clitest.ConfluenceFake) string {
	t.Helper()

	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence(fake.URL))

	return dir
}

func TestConfluenceSearchPrintsAHitALine(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
		`space = DOCS and text ~ "deploy"`)

	// Assert
	want := "98305\tDOCS\tDeploy runbook\n98311\tDOCS\tWe moved\n"
	if err != nil || printed.Stdout != want {
		t.Errorf("confluence search = %v, stdout %q; want %q", err, printed.Stdout, want)
	}

	asked := fake.Asked()
	if len(asked) != 1 || !strings.Contains(asked[0], url.QueryEscape(`space = DOCS and text ~ "deploy"`)) ||
		!strings.Contains(asked[0], "limit=25") {
		t.Errorf("Confluence was asked %q, want the query, 25 at most", asked)
	}
}

func TestConfluenceSearchNotesThatThereIsMore(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
		"type = page", "--limit", "2")

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, "Listed the first 2; Confluence has more.") {
		t.Errorf("confluence search = %v, stderr %q; want a note that there is more", err, printed.Stderr)
	}
}

func TestConfluenceSearchNotesNoMatch(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	fake.Answer("/rest/api/content/search", `{"results":[]}`)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
		"type = page")

	// Assert
	if err != nil || printed.Stdout != "" || !strings.Contains(printed.Stderr, "No pages match.") {
		t.Errorf("confluence search = %v, printed %+v; want nothing on stdout and a note", err, printed)
	}
}

func TestConfluenceSearchJSONIsTheAPIsSearchPage(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
		"type = page", "--json")

	// Assert
	var page api.ConfluenceSearchPage

	decodeErr := json.Unmarshal([]byte(printed.Stdout), &page)
	if err != nil || decodeErr != nil || len(page.Pages) != 2 || page.Next == nil || *page.Next != "cursor:abc123" ||
		page.Pages[0].URL != fake.URL+"/display/DOCS/Deploy+runbook" {
		t.Errorf("confluence search --json = %v (%v), %+v; want the API's page with its next cursor", err,
			decodeErr, page)
	}
}

func TestConfluenceSearchRefusesABlankQueryWithExitTwo(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	_, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search", "  ")

	// Assert
	wantExit(t, err, 2)

	if len(fake.Asked()) != 0 {
		t.Errorf("Confluence was asked %q, want nothing", fake.Asked())
	}
}

func TestConfluenceSearchRefusesALimitOutOfRange(t *testing.T) {
	t.Parallel()

	for _, limit := range []string{"0", "51", "-1"} {
		t.Run(limit, func(t *testing.T) {
			t.Parallel()

			// Arrange
			fake := clitest.ConfluenceServer(t, http.StatusOK)

			// Act
			_, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
				"type = page", "--limit", limit)

			// Assert
			wantExit(t, err, 2)
		})
	}
}

func TestConfluenceWithNoBaseURLExitsThree(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), `{`+clitest.SlackWebhook+`}`)

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), confluenceCommand, "search", "type = page")

	// Assert
	wantExit(t, err, 3)

	if !strings.Contains(printed.Stderr, "confluence.base_url") {
		t.Errorf("stderr = %q, want it to name confluence.base_url", printed.Stderr)
	}
}

func TestConfluenceWithATokenRefusedExitsThree(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), strings.Replace(clitest.WithConfluence(fake.URL), clitest.ConfluenceToken,
		"another-token-for-tests", 1))

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), confluenceCommand, "search", "type = page")

	// Assert
	wantExit(t, err, 3)

	if strings.Contains(printed.Stdout+printed.Stderr, "another-token-for-tests") {
		t.Errorf("the output carries the token:\n%+v", printed)
	}
}

func TestConfluenceUnreachableExitsFive(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), clitest.WithConfluence("http://127.0.0.1:9"))

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), confluenceCommand, "search", "type = page")

	// Assert
	wantExit(t, err, 5)

	if strings.Contains(printed.Stdout+printed.Stderr, clitest.ConfluenceToken) {
		t.Errorf("the output carries the token:\n%+v", printed)
	}
}

func TestConfluenceRefusedCQLIsToldInConfluencesWords(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusBadRequest)
	fake.Answer("/rest/api/content/search", `{"statusCode":400,"message":"Could not parse cql : type = page or"}`)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
		"type = page or")

	// Assert
	wantExit(t, err, 1)

	if !strings.Contains(printed.Stderr, "Could not parse cql") {
		t.Errorf("stderr = %q, want Confluence's reason", printed.Stderr)
	}
}

func TestSearchListsTwentyFiveUnlessToldAndFiftyAtMost(t *testing.T) {
	t.Parallel()

	// Arrange
	search, _, err := wiki.NewCmd().Find([]string{"search"})
	if err != nil {
		t.Fatalf("finding confluence search: %v", err)
	}

	// Act
	limit := search.Flags().Lookup("limit")

	// Assert
	if limit == nil || limit.DefValue != "25" || !strings.Contains(limit.Usage, "1 to 50") {
		t.Errorf("--limit = %+v, want 25 by default, 1 to 50 said", limit)
	}
}

func TestConfluenceSearchOfTheLastPageNotesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	fake.Answer("/rest/api/content/search", `{"results":[{"id":"7","type":"page","title":"Only",`+
		`"space":{"key":"DOCS"}}]}`)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, "search",
		"type = page")

	// Assert
	if err != nil || printed.Stdout != "7\tDOCS\tOnly\n" || printed.Stderr != "" {
		t.Errorf("confluence search = %v, printed %+v; want the one hit and no note", err, printed)
	}
}

func TestAConfigurationThatCannotBeReadExitsThree(t *testing.T) {
	t.Parallel()

	for _, command := range [][]string{{"search", "type = page"}, {"page", "7"}} {
		t.Run(command[0], func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			clitest.WriteFile(t, clitest.Home(t), `{"confluence": `)

			// Act
			_, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), append([]string{confluenceCommand},
				command...)...)

			// Assert
			wantExit(t, err, 3)
		})
	}
}

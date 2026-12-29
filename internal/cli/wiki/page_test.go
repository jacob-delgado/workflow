// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiki_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// pageCommand reads a page.
const pageCommand = "page"

func TestConfluencePagePrintsTheTitleTheAddressAndTheText(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		"98305")

	// Assert
	want := "Deploy runbook\n" + fake.URL + "/pages/viewpage.action?pageId=98305\n\n# Deploy\n\nRun make deploy.\n"
	if err != nil || printed.Stdout != want {
		t.Errorf("confluence page = %v, stdout %q; want %q", err, printed.Stdout, want)
	}
}

func TestConfluencePageJSONIsTheAPIsPage(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		"98305", "--json")

	// Assert
	var page api.ConfluencePage

	decodeErr := json.Unmarshal([]byte(printed.Stdout), &page)
	if err != nil || decodeErr != nil || page.ID != "98305" || page.Kind != api.ConfluenceKindPage ||
		page.Text != "# Deploy\n\nRun make deploy." || page.Cut {
		t.Errorf("confluence page --json = %v (%v), %+v; want the API's page", err, decodeErr, page)
	}
}

func TestConfluencePageTakesALinkOnTheConfiguredHost(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		fake.URL+"/display/DOCS/Deploy+runbook")

	// Assert
	asked := fake.Asked()
	if err != nil || !strings.HasPrefix(printed.Stdout, "Deploy runbook\n") || len(asked) != 2 ||
		!strings.Contains(asked[0], "title=Deploy+runbook") {
		t.Errorf("confluence page = %v, asked %q; want the page found by its title, then read", err, asked)
	}
}

func TestConfluencePageRefusesALinkOnAnotherHostWithExitTwo(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		"https://evil.example/display/DOCS/Runbook")

	// Assert
	wantExit(t, err, 2)

	if len(fake.Asked()) != 0 || strings.Contains(printed.Stderr, "evil") {
		t.Errorf("asked %q, stderr %q; want nothing asked, no host named", fake.Asked(), printed.Stderr)
	}
}

func TestConfluencePageThatIsMissingExitsOne(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		"4242424")

	// Assert
	wantExit(t, err, 1)

	if !strings.Contains(printed.Stderr, "no such content") {
		t.Errorf("stderr = %q, want the page said to be missing", printed.Stderr)
	}
}

func TestConfluencePageNotesTextThatWasCut(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	fake.Answer("/rest/api/content/98305", `{"id":"98305","type":"page","title":"Long",`+
		`"body":{"storage":{"value":"<p>read</p><p title=\"never closed"}}}`)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		"98305")

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, "The page's text was cut") {
		t.Errorf("confluence page = %v, stderr %q; want a note that the text was cut", err, printed.Stderr)
	}
}

func TestConfluencePageHelpSaysBothReasonsTextIsCut(t *testing.T) {
	t.Parallel()

	// Act
	output, err := clitest.Run(t, t.TempDir(), confluenceCommand, pageCommand, "--help")

	// Assert
	help := strings.Join(strings.Fields(output), " ")
	if err != nil || !strings.Contains(help, "past 100000 characters") || !strings.Contains(help, "cannot be read") {
		t.Errorf("confluence page --help = %v, %q; want it to say text is cut past the bound and past "+
			"markup that cannot be read", err, help)
	}
}

func TestAPageTitleNeverReachesTheTerminalAsASequence(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)
	fake.Answer("/rest/api/content/98305", `{"id":"98305","type":"page","title":"Run\u001b]52;c;eA==\u0007book",`+
		`"body":{"storage":{"value":"<p>x</p>"}}}`)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), confluenceCommand, pageCommand,
		"98305")

	// Assert
	if err != nil || strings.ContainsAny(printed.Stdout, "\x1b\x07") {
		t.Errorf("confluence page = %v, stdout %q; want no control byte", err, printed.Stdout)
	}
}

func TestConfluenceNeverPrintsTheToken(t *testing.T) {
	t.Parallel()

	// Arrange
	fake := clitest.ConfluenceServer(t, http.StatusOK)

	// Act
	printed, err := clitest.RunStreams(t, wikiAt(t, fake), clitest.UnusedPrompt(t), "--verbose", confluenceCommand,
		pageCommand, "98305", "--json")

	// Assert
	if err != nil || strings.Contains(printed.Stdout+printed.Stderr, clitest.ConfluenceToken) {
		t.Errorf("confluence page = %v; the token reached the output:\n%+v", err, printed)
	}
}

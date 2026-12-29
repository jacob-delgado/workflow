// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
)

func TestPageAsksForTheStorageBodySpaceAndVersion(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "page.json"))

	// Act
	_, err := clientOf(server).Page(t.Context(), "98305")

	// Assert
	sent := requests.all()
	if err != nil || len(sent) != 1 || sent[0].URL.Path != contextPath+"/rest/api/content/98305" ||
		sent[0].URL.Query().Get("expand") != "body.storage,space,version" {
		t.Errorf("Page = %v, sent %v; want content/98305 with its storage body, space and version", err, sent)
	}
}

func TestPageTextIsTheStorageAsText(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "page.json"))

	// Act
	page, err := clientOf(server).Page(t.Context(), "98305")

	// Assert
	if err != nil || page.Text != "# Deploy\n\nRun make deploy." || page.Cut || page.Title != runbook ||
		page.Space != docsSpace || page.SpaceName != "Documentation" || page.Version != 7 ||
		page.Kind != confluence.KindPage || page.WebPath != "/pages/viewpage.action?pageId=98305" {
		t.Errorf("Page = %v, %+v; want the runbook, its text from its storage format", err, page)
	}
}

func TestAMissingPageIsNotFound(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusNotFound, notFoundFixture))

	// Act
	_, err := clientOf(server).Page(t.Context(), "424242")

	// Assert
	if !errors.Is(err, confluence.ErrNotFound) {
		t.Errorf("Page = %v, want ErrNotFound", err)
	}
}

func TestAnAttachmentIsNotAPage(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "attachment.json"))

	// Act
	_, err := clientOf(server).Page(t.Context(), "98400")

	// Assert
	if !errors.Is(err, confluence.ErrNotAPage) {
		t.Errorf("Page = %v, want ErrNotAPage", err)
	}
}

func TestAPageIDThatIsNoNumberIsRefusedUnsent(t *testing.T) {
	t.Parallel()

	for _, given := range []confluence.PageID{"", "98305/../../admin", "-1", "9999999999999999999", "12a"} {
		t.Run(string(given), func(t *testing.T) {
			t.Parallel()

			// Arrange
			server, requests := fakeConfluence(t, answering(t, http.StatusOK, "page.json"))

			// Act
			_, err := clientOf(server).Page(t.Context(), given)

			// Assert
			if !errors.Is(err, confluence.ErrNotAPageID) || len(requests.all()) != 0 {
				t.Errorf("Page(%q) = %v after %d requests, want ErrNotAPageID and nothing sent", given, err,
					len(requests.all()))
			}
		})
	}
}

func TestPageTitledFindsTheOnePageOfThatTitle(t *testing.T) {
	t.Parallel()

	// Arrange
	server, requests := fakeConfluence(t, answering(t, http.StatusOK, "titled-one.json"))

	// Act
	found, err := clientOf(server).PageTitled(t.Context(), docsSpace, `Deploy "runbook" & more`)

	// Assert
	sent := requests.all()
	query := sent[0].URL.Query()

	if err != nil || found != "98305" || sent[0].URL.Path != contextPath+"/rest/api/content" ||
		query.Get("spaceKey") != docsSpace || query.Get("title") != `Deploy "runbook" & more` ||
		query.Get("type") != "page" || query.Get("limit") != "2" {
		t.Errorf("PageTitled = %q, %v, sent %s; want 98305, asked by space and title", found, err, sent[0].URL)
	}
}

func TestPageTitledRefusesNoneOrTwo(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		fixture string
		want    error
	}{
		"none": {fixture: "titled-none.json", want: confluence.ErrNoSuchPage},
		"two":  {fixture: "titled-two.json", want: confluence.ErrAmbiguousTitle},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			server, _ := fakeConfluence(t, answering(t, http.StatusOK, tt.fixture))

			// Act
			_, err := clientOf(server).PageTitled(t.Context(), docsSpace, runbook)

			// Assert
			if !errors.Is(err, tt.want) {
				t.Errorf("PageTitled = %v, want %v", err, tt.want)
			}
		})
	}
}

// docsSpace is the space the pages here are in, and runbook the title of
// the one most of them read.
const (
	docsSpace = "DOCS"
	runbook   = "Deploy runbook"
)

// wiki is a client of the Confluence at base, which sends nothing.
func wiki(base string) confluence.Client {
	return confluence.New(nil, config.Confluence{BaseURL: base, Token: token})
}

func TestAddressIsTheBaseAndTheWebPath(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		base, path, want string
	}{
		"a path": {
			base: "https://wiki.example.com", path: "/display/DOCS/Runbook",
			want: "https://wiki.example.com/display/DOCS/Runbook",
		},
		"a context path": {
			base: "https://example.com/confluence/", path: "/display/DOCS/Runbook",
			want: "https://example.com/confluence/display/DOCS/Runbook",
		},
		"a path with an escaped slash": {
			base: "https://example.com/confluence", path: "/display/DOCS/A%2FB?x=1",
			want: "https://example.com/confluence/display/DOCS/A%2FB?x=1",
		},
		"a path with its query": {
			base: "https://wiki.example.com", path: "/pages/viewpage.action?pageId=98305",
			want: "https://wiki.example.com/pages/viewpage.action?pageId=98305",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			address, err := wiki(tt.base).Address(tt.path)

			// Assert
			if err != nil || address != tt.want {
				t.Errorf("Address = %q, %v; want %q", address, err, tt.want)
			}
		})
	}
}

func TestAWebPathThatIsAnAddressIsRefused(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"https://evil.example/x", "//evil.example/x", `/\evil.example`, "display/DOCS/x", "", "javascript:alert(1)",
		"https://ana:sekret@wiki.example.com/x",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			// Act
			address, err := wiki("https://wiki.example.com").Address(path)

			// Assert
			if !errors.Is(err, confluence.ErrNotAWebPath) || address != "" || strings.Contains(err.Error(), "evil") {
				t.Errorf("Address(%q) = %q, %v; want ErrNotAWebPath, quoting nothing", path, address, err)
			}
		})
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report_test

// Confluence's answers in the API's shapes, each hit and page carrying the
// link it is opened at; and Confluence's failures told in its own words,
// never Jira's, never naming a host.

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/report"
)

// docsSpace is the space the pages here are in.
const docsSpace = "DOCS"

// wikiAddress is the link a web path is opened at, under a made-up address.
func wikiAddress(webPath string) (string, error) {
	if webPath == "" {
		return "", confluence.ErrNotAWebPath
	}

	return "https://wiki.example.com" + webPath, nil
}

func TestConfluenceResultsCarryEachHitsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	updated := time.Date(2026, time.November, 2, 10, 15, 30, 0, time.UTC)
	results := confluence.Results{Hits: []confluence.Hit{
		{
			ID: "98305", Kind: confluence.KindPage, Title: "Runbook", Space: docsSpace, SpaceName: "Docs",
			WebPath: "/x", Version: 7, When: updated,
		},
		{ID: "98306", Kind: confluence.KindOther, Title: "Plugin's", Space: docsSpace, SpaceName: "Documentation"},
	}}

	// Act
	page := report.ConfluenceResults(results, wikiAddress)

	// Assert
	first, second := page.Pages[0], page.Pages[1]
	if len(page.Pages) != 2 || first.URL != "https://wiki.example.com/x" || first.Kind != api.ConfluenceKindPage ||
		first.UpdatedAt == nil || !first.UpdatedAt.Equal(updated) || second.URL != "" ||
		second.Kind != api.ConfluenceKindOther || second.UpdatedAt != nil {
		t.Errorf("ConfluenceResults = %+v, want each hit with its link, no time where none was given", page)
	}
}

func TestTheLastConfluencePageHasNoNext(t *testing.T) {
	t.Parallel()

	// Act
	page := report.ConfluenceResults(confluence.Results{}, wikiAddress)

	// Assert
	if page.Next != nil || page.Pages == nil {
		t.Errorf("ConfluenceResults = %+v, want no next and an empty list, not null", page)
	}
}

func TestAConfluencePageWithMoreCarriesTheCursorAfter(t *testing.T) {
	t.Parallel()

	// Arrange
	next, err := confluence.ParseCursor("start:25")
	if err != nil {
		t.Fatalf("ParseCursor: %v", err)
	}

	// Act
	page := report.ConfluenceResults(confluence.Results{Next: next, More: true}, wikiAddress)

	// Assert
	if page.Next == nil || *page.Next != "start:25" {
		t.Errorf("ConfluenceResults next = %v, want start:25", page.Next)
	}
}

func TestAConfluencePageCarriesItsTextAndCut(t *testing.T) {
	t.Parallel()

	// Arrange
	read := confluence.Page{
		ID: "98305", Kind: confluence.KindBlogPost, Title: "Runbook", Space: docsSpace, SpaceName: "Documentation",
		WebPath: "/x", Version: 2, Text: "# Deploy", Cut: true,
	}

	// Act
	page := report.ConfluencePage(read, wikiAddress)

	// Assert
	if page.ID != "98305" || page.Kind != api.ConfluenceKindBlogpost || page.Text != "# Deploy" || !page.Cut ||
		page.URL != "https://wiki.example.com/x" || page.SpaceKey != docsSpace || page.UpdatedAt != nil {
		t.Errorf("ConfluencePage = %+v, want the page's facts, text and cut", page)
	}
}

func TestConfluencesFaultsAreToldInItsOwnWords(t *testing.T) {
	t.Parallel()

	const (
		unprocessable = api.ProblemCodeUnprocessable
		key           = "confluence.base_url"
	)

	anonymous := fmt.Errorf("%w: %w", confluence.ErrUnauthorized, confluence.ErrServedAnonymously)
	unreachable := fmt.Errorf("%w at https://wiki.internal.example: dial", confluence.ErrUnreachable)

	cases := map[string]struct {
		err      error
		code     api.ProblemCode
		contains string
	}{
		"a bad address": {
			err:  fmt.Errorf("%w: %w", confluence.ErrBadAddress, config.ErrInvalidConfluenceURL),
			code: unprocessable, contains: key,
		},
		"refused":       {err: confluence.ErrRejected, code: unprocessable, contains: "Confluence refused"},
		"unauthorized":  {err: confluence.ErrUnauthorized, code: unprocessable, contains: "Confluence did not accept"},
		"anonymous":     {err: anonymous, code: unprocessable, contains: "Confluence did not accept"},
		"no API":        {err: confluence.ErrNoAPI, code: unprocessable, contains: "no Confluence API"},
		"not found":     {err: confluence.ErrNotFound, code: api.ProblemCodeNotFound, contains: "no such page"},
		"no such title": {err: confluence.ErrNoSuchPage, code: api.ProblemCodeNotFound, contains: "no such page"},
		"two titles":    {err: confluence.ErrAmbiguousTitle, code: unprocessable, contains: "more than one page"},
		"not a page":    {err: confluence.ErrNotAPage, code: unprocessable, contains: "not a page"},
		"unreachable":   {err: unreachable, code: api.ProblemCodeUnreachable, contains: "could not be reached"},
		"not set":       {err: confluence.ErrNotConfigured, code: api.ProblemCodeNotSetUp, contains: key},
		"no token": {
			err: confluence.ErrNoCredential, code: api.ProblemCodeNotSetUp, contains: "workflow secret set confluence",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			fault, known := report.Classify(tt.err, report.SharedFaults().All())

			// Assert
			if !known || fault.Code != tt.code || !strings.Contains(fault.Detail, tt.contains) ||
				strings.Contains(fault.Detail, "jira") || strings.Contains(fault.Detail, "wiki.internal") {
				t.Errorf("Classify(%v) = %+v, %t; want %s saying %q, naming neither Jira nor a host", tt.err,
					fault, known, tt.code, tt.contains)
			}
		})
	}
}

func TestAConfluenceBadAddressIsToldAsConfluencesNotJiras(t *testing.T) {
	t.Parallel()

	// Arrange
	err := config.FieldError{Key: "confluence.base_url", Err: config.ErrCredentialInConfluenceURL}

	// Act
	fault, known := report.Classify(fmt.Errorf("%w: %w", config.ErrInvalid, err), report.SharedFaults().All())

	// Assert
	if known && strings.Contains(fault.Detail, "jira.base_url") {
		t.Errorf("Classify = %+v, want no Jira words for Confluence's address", fault)
	}

	if errors.Is(err, config.ErrCredentialInBaseURL) {
		t.Errorf("Confluence's login refusal is Jira's sentinel too")
	}
}

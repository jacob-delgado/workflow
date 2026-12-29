// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence_test

// The client's answers at their edges: an answer that is no answer, a
// reason too long to tell, and links and paths that name no page.

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/confluence"
)

// jsonHeader is the header of an answer in JSON.
func jsonHeader() http.Header {
	return http.Header{"Content-Type": {"application/json"}}
}

// answeredWith is a client whose every request is answered status, with
// header and body, by no server at all.
func answeredWith(status int, header http.Header, body string) confluence.Client {
	return confluence.New(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	}, config.Confluence{BaseURL: wikiBase, Token: token})
}

func TestAnAnswerWithNoMediaTypeIsNotJSON(t *testing.T) {
	t.Parallel()

	// Act
	_, err := answeredWith(http.StatusOK, http.Header{}, `{}`).CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrNotJSON) {
		t.Errorf("CurrentUser = %v, want ErrNotJSON", err)
	}
}

func TestAMalformedAnswerIsSaidSo(t *testing.T) {
	t.Parallel()

	// Arrange
	client := answeredWith(http.StatusOK, jsonHeader(), `{"type":`)

	// Act
	_, err := client.CurrentUser(t.Context())

	// Assert
	if err == nil || !strings.Contains(err.Error(), "reading Confluence's answer") {
		t.Errorf("CurrentUser = %v, want the answer said to be unreadable", err)
	}
}

func TestAReasonTooLongToReadIsLeftOut(t *testing.T) {
	t.Parallel()

	// Arrange
	body := `{"message":"` + strings.Repeat("x", 70<<10) + `"}`
	client := answeredWith(http.StatusBadRequest, jsonHeader(), body)

	// Act
	_, err := client.CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrRejected) || strings.Contains(err.Error(), "xxx") {
		t.Errorf("CurrentUser = %.80v, want ErrRejected alone", err)
	}
}

func TestALongReasonIsCutShort(t *testing.T) {
	t.Parallel()

	// Arrange
	body := `{"message":"` + strings.Repeat("y", 2000) + `"}`
	client := answeredWith(http.StatusBadRequest, jsonHeader(), body)

	// Act
	_, err := client.CurrentUser(t.Context())

	// Assert
	if !errors.Is(err, confluence.ErrRejected) || len(err.Error()) > 600 || !strings.HasSuffix(err.Error(), "…") {
		t.Errorf("CurrentUser = %.80v (%d bytes), want Confluence's reason cut short", err, len(err.Error()))
	}
}

func TestABlogPostIsReadAsAPage(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "blogpost.json"))

	// Act
	page, err := clientOf(server).Page(t.Context(), "98305")

	// Assert
	if err != nil || page.Kind != confluence.KindBlogPost {
		t.Errorf("Page = %v, kind %q; want the blog post read", err, page.Kind)
	}
}

func TestPageTitledToldNoIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusUnauthorized, notFoundFixture))

	// Act
	_, err := clientOf(server).PageTitled(t.Context(), docsSpace, runbook)

	// Assert
	if !errors.Is(err, confluence.ErrUnauthorized) {
		t.Errorf("PageTitled = %v, want ErrUnauthorized", err)
	}
}

func TestAnAddressWithNoConfluenceIsNotConfigured(t *testing.T) {
	t.Parallel()

	// Act
	_, err := wiki("").Address("/display/DOCS/Runbook")

	// Assert
	if !errors.Is(err, confluence.ErrNotConfigured) {
		t.Errorf("Address = %v, want ErrNotConfigured", err)
	}
}

func TestAWebPathThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()

	// Act
	_, err := wiki(wikiBase).Address("/display/%zz")

	// Assert
	if !errors.Is(err, confluence.ErrNotAWebPath) {
		t.Errorf("Address = %v, want ErrNotAWebPath", err)
	}
}

func TestANextLinkThatCannotBeReadIsTheLastPage(t *testing.T) {
	t.Parallel()

	// Arrange
	server, _ := fakeConfluence(t, answering(t, http.StatusOK, "search-badnext.json"))

	// Act
	results, err := clientOf(server).Search(t.Context(), deployQuery, confluence.Cursor{}, 25)

	// Assert
	if err != nil || results.More {
		t.Errorf("Search = %v, more %t; want the last page", err, results.More)
	}
}

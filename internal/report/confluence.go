// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/confluence"
)

// ConfluenceResults is a page of a Confluence search in the API's shape:
// each hit with the link address gives it, none where Confluence gave no
// path under its address, and the cursor of the page after where there is
// one.
func ConfluenceResults(
	results confluence.Results, address func(webPath string) (string, error),
) api.ConfluenceSearchPage {
	pages := make([]api.ConfluencePageHit, 0, len(results.Hits))
	for _, hit := range results.Hits {
		pages = append(pages, api.ConfluencePageHit{
			ID: string(hit.ID), Kind: confluenceKind(hit.Kind), Title: hit.Title, SpaceKey: string(hit.Space),
			SpaceName: hit.SpaceName, URL: linkTo(hit.WebPath, address), Version: hit.Version,
			UpdatedAt: madeAt(hit.When),
		})
	}

	page := api.ConfluenceSearchPage{Pages: pages, Next: nil}
	if results.More {
		next := results.Next.String()
		page.Next = &next
	}

	return page
}

// ConfluencePage is a page read from Confluence in the API's shape, with
// the link address gives it.
func ConfluencePage(page confluence.Page, address func(webPath string) (string, error)) api.ConfluencePage {
	return api.ConfluencePage{
		ID: string(page.ID), Kind: confluenceKind(page.Kind), Title: page.Title, SpaceKey: string(page.Space),
		SpaceName: page.SpaceName, URL: linkTo(page.WebPath, address), Version: page.Version,
		UpdatedAt: madeAt(page.When), Text: page.Text, Cut: page.Cut,
	}
}

// confluenceKind is a kind as the API spells it. A map keyed by every kind,
// so exhaustive names one added later until it is spelled here.
func confluenceKind(kind confluence.Kind) api.ConfluenceKind {
	return map[confluence.Kind]api.ConfluenceKind{
		confluence.KindPage:       api.ConfluenceKindPage,
		confluence.KindBlogPost:   api.ConfluenceKindBlogpost,
		confluence.KindComment:    api.ConfluenceKindComment,
		confluence.KindAttachment: api.ConfluenceKindAttachment,
		confluence.KindOther:      api.ConfluenceKindOther,
	}[kind]
}

// linkTo is the link address gives a web path, or none where it gives
// none.
func linkTo(webPath string, address func(webPath string) (string, error)) string {
	link, err := address(webPath)
	if err != nil {
		return ""
	}

	return link
}

// madeAt is when a version was made, none where Confluence gave no time.
func madeAt(when time.Time) *time.Time {
	if when.IsZero() {
		return nil
	}

	return &when
}

// confluenceFaults are Confluence's failures. The client refuses the first
// classes before it asks Confluence anything, so their details name what to
// set; the rest say what Confluence did, never where it is.
func confluenceFaults() []Class {
	return []Class{
		{
			Causes: []error{confluence.ErrNotConfigured},
			Code:   api.ProblemCodeUnprocessable,
			Detail: setUpDetail(confluence.ErrNotConfigured),
		},
		{
			Causes: []error{confluence.ErrNoCredential},
			Code:   api.ProblemCodeUnprocessable,
			Detail: setUpDetail(confluence.ErrNoCredential),
		},
		{
			Causes: []error{confluence.ErrBadAddress},
			Code:   api.ProblemCodeUnprocessable,
			Detail: "confluence.base_url is not a usable address; workflow doctor checks it",
		},
		{
			Causes: []error{confluence.ErrRejected},
			Code:   api.ProblemCodeUnprocessable, Detail: "Confluence refused the request",
		},
		{
			Causes: []error{confluence.ErrUnauthorized, confluence.ErrForbidden},
			Code:   api.ProblemCodeUnprocessable,
			Detail: "Confluence did not accept the token; workflow doctor --online checks it",
		},
		{
			Causes: []error{confluence.ErrNoAPI, confluence.ErrNotJSON},
			Code:   api.ProblemCodeUnprocessable,
			Detail: "no Confluence API answers at confluence.base_url; workflow doctor checks it",
		},
		{
			Causes: []error{confluence.ErrNotFound, confluence.ErrNoSuchPage},
			Code:   api.ProblemCodeNotFound, Detail: "no such page, or the token cannot see it",
		},
		{
			Causes: []error{confluence.ErrAmbiguousTitle},
			Code:   api.ProblemCodeUnprocessable,
			Detail: "more than one page has that title in that space; name it by its id",
		},
		{
			Causes: []error{confluence.ErrNotAPage},
			Code:   api.ProblemCodeUnprocessable, Detail: "that content is not a page or a blog post",
		},
	}
}

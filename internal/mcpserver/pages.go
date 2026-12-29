// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/confluence"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// linkedPage is a page an issue links to: its title, its address, the
// summary the tracker keeps of it, and a Confluence page's id.
type linkedPage struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Summary string `json:"summary,omitempty"`
	PageID  string `json:"page_id,omitempty"`
}

// pagesAnswer is the pages an issue links to: its Confluence pages, and its
// other web links.
type pagesAnswer struct {
	Pages     []linkedPage `json:"pages"`
	Links     []linkedPage `json:"links"`
	Untrusted []string     `json:"untrusted"`
}

// offerPages adds issue_pages, and where Confluence is configured the tools
// that read it.
func (t tools) offerPages(server *mcp.Server) {
	about := "List the Confluence pages and the other web pages a Jira issue links to, with each one's " +
		"address; a forge issue keeps its links on its own page, so it has none here."
	if t.deps.Config.Confluence.Configured() {
		about += " Pass a Confluence page's page_id, or its url, to page_read to read it: page_id is given " +
			"only for a page on the configured Confluence."
	}

	offer(server, t, toolSpec{name: "issue_pages", write: tier.NoWrite, about: about}, t.issuePages)
	t.offerConfluence(server)
}

// issuePages reads the pages the issue input names links to, a Confluence
// page told from any other.
func (t tools) issuePages(ctx context.Context, input issueKeyInput) (pagesAnswer, error) {
	if t.deps.Jira.LinkedPages == nil {
		return pagesAnswer{}, errNoTracker
	}

	key, err := issueKey(input.Key)
	if err != nil {
		return pagesAnswer{}, err
	}

	links, err := t.deps.Jira.LinkedPages(ctx, key)
	if err != nil {
		return pagesAnswer{}, err
	}

	answer := pagesAnswer{
		Pages: []linkedPage{}, Links: []linkedPage{},
		Untrusted: []string{
			"pages[].title", "pages[].url", "pages[].summary", "pages[].page_id",
			"links[].title", "links[].url", "links[].summary", "links[].page_id",
		},
	}

	for _, link := range links {
		page := linkedPage{Title: link.Title, URL: link.URL, Summary: link.Summary, PageID: link.PageID}
		if link.Kind == jira.LinkConfluencePage {
			answer.Pages = append(answer.Pages, t.readable(page))
		} else {
			answer.Links = append(answer.Links, page)
		}
	}

	return answer, nil
}

// readable is page as page_read may be handed it: without its page_id where
// its url is not under the configured Confluence's address, on another
// host, or outside its path, whose page of the same id page_read would read
// in its place.
func (t tools) readable(page linkedPage) linkedPage {
	configured := t.deps.Config.Confluence
	if configured.Configured() && !confluence.Within(configured.BaseURL, page.URL) {
		page.PageID = ""
	}

	return page
}

// confluenceHits is the most hits confluence_search answers a page with.
const confluenceHits = 25

// errNotAPage is a page_read naming no page on the configured Confluence:
// one on another host, which is never asked, or no link to a page at all.
var errNotAPage = fmt.Errorf("%w: give the page's id, as issue_pages' page_id, or its url on the "+
	"configured Confluence: .../pages/viewpage.action?pageId=ID, .../spaces/KEY/pages/ID/... or "+
	".../display/KEY/Title; a link on any other host is never read", errRefused)

// confluenceSearchInput is what confluence_search is asked.
type confluenceSearchInput struct {
	CQL   string `json:"cql"             jsonschema:"the query, in Confluence's CQL"`
	After string `json:"after,omitempty" jsonschema:"the next value of the page before, to read the page after it"`
}

// confluenceSearchAnswer is a page of what a CQL query finds.
type confluenceSearchAnswer struct {
	Page      api.ConfluenceSearchPage `json:"page"`
	Untrusted []string                 `json:"untrusted"`
}

// pageReadInput is what page_read is asked.
type pageReadInput struct {
	Page string `json:"page" jsonschema:"its id, as issue_pages' page_id, or its url on the Confluence configured"`
}

// pageReadAnswer is a page as plain text.
type pageReadAnswer struct {
	Page      api.ConfluencePage `json:"page"`
	Untrusted []string           `json:"untrusted"`
}

// offerConfluence adds confluence_search and page_read where Confluence is
// configured: both only read.
func (t tools) offerConfluence(server *mcp.Server) {
	if !t.deps.Config.Confluence.Configured() {
		return
	}

	offer(server, t, toolSpec{
		name: "confluence_search", write: tier.NoWrite,
		about: "Search Confluence with a CQL query, one page of at most 25 hits at a time: pass the page's " +
			"next value back as after, with the same query, for the page after it. Pass a hit's id to page_read.",
	}, t.confluenceSearch)
	offer(server, t, toolSpec{
		name: "page_read", write: tier.NoWrite,
		about: "Read a Confluence page or blog post as plain text, named by its id or by its url on the " +
			"configured Confluence; text past 100000 characters, or past markup that cannot be read, is cut, " +
			"and cut says so.",
	}, t.pageRead)
}

// confluenceSearch reads the page of input's query that follows input's
// cursor, refusing a query the client refuses unsent, blank or past its
// cap, or a cursor no page gave, before Confluence is asked, and saying Confluence's own reason for a query
// it refused, marked as Confluence's.
func (t tools) confluenceSearch(ctx context.Context, input confluenceSearchInput) (confluenceSearchAnswer, error) {
	query := strings.TrimSpace(input.CQL)

	err := confluence.CheckQuery(query)
	if err != nil {
		return confluenceSearchAnswer{}, fmt.Errorf("%w: %w", errRefused, err)
	}

	after, err := confluence.ParseCursor(input.After)
	if err != nil {
		return confluenceSearchAnswer{}, fmt.Errorf("%w: after: %w", errRefused, err)
	}

	results, err := t.deps.Confluence.Search(ctx, query, after, confluenceHits)
	if errors.Is(err, confluence.ErrRejected) {
		return confluenceSearchAnswer{}, fmt.Errorf("%w: Confluence refused the query; %s", errRefused,
			quoted("Confluence's words", err.Error()))
	}

	if err != nil {
		return confluenceSearchAnswer{}, err
	}

	return confluenceSearchAnswer{
		Page: report.ConfluenceResults(results, t.deps.Confluence.Address),
		Untrusted: []string{
			"page.pages[].id", "page.pages[].title", "page.pages[].space_key", "page.pages[].space_name",
			"page.pages[].url", "page.next",
		},
	}, nil
}

// pageRead reads the page input names, refusing words that name no page on
// the configured Confluence before it is asked, in words that name no host.
func (t tools) pageRead(ctx context.Context, input pageReadInput) (pageReadAnswer, error) {
	ref, err := t.deps.Confluence.Reference(input.Page)
	if errors.Is(err, confluence.ErrOtherHost) || errors.Is(err, confluence.ErrNotAPageLink) {
		return pageReadAnswer{}, errNotAPage
	}

	if err != nil {
		return pageReadAnswer{}, err
	}

	page, err := t.deps.Confluence.Page(ctx, ref)
	if err != nil {
		return pageReadAnswer{}, err
	}

	return pageReadAnswer{
		Page: report.ConfluencePage(page, t.deps.Confluence.Address),
		Untrusted: []string{
			"page.id", "page.title", "page.space_key", "page.space_name", "page.url", "page.text",
		},
	}, nil
}

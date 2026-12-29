// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jacob-delgado/workflow/internal/jira"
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

// offerPages adds issue_pages.
func (t tools) offerPages(server *mcp.Server) {
	offer(server, t, toolSpec{
		name: "issue_pages", write: tier.NoWrite,
		about: "List the Confluence pages and the other web pages a Jira issue links to, with each one's " +
			"address; a forge issue keeps its links on its own page, so it has none here.",
	}, t.issuePages)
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
			answer.Pages = append(answer.Pages, page)
		} else {
			answer.Links = append(answer.Links, page)
		}
	}

	return answer, nil
}

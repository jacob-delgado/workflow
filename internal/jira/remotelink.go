// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jira

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// confluenceApplication is the application type Jira gives a link to a
// Confluence page, made by Confluence or by the issue's "Confluence page"
// link.
const confluenceApplication = "com.atlassian.confluence"

// LinkKind is what a remote link on an issue points at.
type LinkKind int

const (
	// LinkWeb is a web page of any other kind.
	LinkWeb LinkKind = iota
	// LinkConfluencePage is a Confluence page.
	LinkConfluencePage
)

// RemoteLink is a link on an issue to a page outside Jira: its kind, its
// title, its address and the summary Jira keeps of it, and, for a Confluence
// page, the page's id.
type RemoteLink struct {
	Kind    LinkKind
	Title   string
	URL     string
	Summary string
	// PageID is a Confluence page's id, read from the link's global id;
	// empty for a web link.
	PageID string
}

// wireRemoteLink is one link as Jira's remote-link API gives it.
type wireRemoteLink struct {
	GlobalID    string `json:"globalId"`
	Application struct {
		Type string `json:"type"`
	} `json:"application"`
	Object struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Summary string `json:"summary"`
	} `json:"object"`
}

// RemoteLinks is every link on an issue to a page outside Jira, a Confluence
// page told from any other, in the order Jira lists them. A link whose
// address is not an http or https one is left out: Jira stores whatever its
// author typed, and a javascript: or file: address is not a page anyone
// should be sent to.
func (c Client) RemoteLinks(ctx context.Context, issueKey Key) ([]RemoteLink, error) {
	request, err := c.newRequest(ctx, http.MethodGet, issuePath(issueKey)+"/remotelink", nil)

	wire, err := decode[[]wireRemoteLink](c, request, err)
	if err != nil {
		return nil, err
	}

	links := make([]RemoteLink, 0, len(wire))
	for _, link := range wire {
		if !webAddress(link.Object.URL) {
			continue
		}

		links = append(links, link.remoteLink())
	}

	return links, nil
}

// remoteLink is the wire link as a RemoteLink, a Confluence page by its
// application's type.
func (w wireRemoteLink) remoteLink() RemoteLink {
	link := RemoteLink{Kind: LinkWeb, Title: w.Object.Title, URL: w.Object.URL, Summary: w.Object.Summary}
	if w.Application.Type == confluenceApplication {
		link.Kind, link.PageID = LinkConfluencePage, pageID(w.GlobalID)
	}

	return link
}

// pageID is the page a Confluence link's global id names, appId=…&pageId=…,
// or empty when it names none.
func pageID(globalID string) string {
	values, err := url.ParseQuery(globalID)
	if err != nil {
		return ""
	}

	return values.Get("pageId")
}

// webAddress reports an absolute http or https address with a host.
func webAddress(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return false
	}

	scheme := strings.ToLower(parsed.Scheme)

	return scheme == "https" || scheme == "http"
}

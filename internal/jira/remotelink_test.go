// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package jira_test

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jira"
)

// remoteLinksBody is shaped like Data Center's GET
// /rest/api/2/issue/{key}/remotelink, as Atlassian documents it: a
// Confluence page linked from the issue, a web link added by hand, a link
// whose address runs a script, and one with no address at all.
const remoteLinksBody = `[` +
	`{"id":10000,"globalId":"appId=4d1d0b0f-0000-3c36-b1c4-6e7a2f0b9c11&pageId=983041",` +
	`"application":{"type":"com.atlassian.confluence","name":"Confluence"},"relationship":"Wiki Page",` +
	`"object":{"url":"https://wiki.example.com/pages/viewpage.action?pageId=983041",` +
	`"title":"Login design","summary":"How sign-in works"}},` +
	`{"id":10001,"object":{"url":"https://status.example.com/incident/7","title":"Incident 7"}},` +
	`{"id":10002,"object":{"url":"javascript:alert(1)","title":"Click me"}},` +
	`{"id":10003,"object":{"title":"Nowhere"}}` +
	`]`

// remoteLinksServer is a Jira that answers remoteLinksBody, and a record of
// the escaped path it was asked.
func remoteLinksServer(t *testing.T) (jira.Client, *atomic.Value) {
	t.Helper()

	var asked atomic.Value

	client := serve(t, func(writer http.ResponseWriter, request *http.Request) {
		asked.Store(request.Method + " " + request.URL.EscapedPath())
		answer(remoteLinksBody, "fred")(writer, request)
	})

	return client, &asked
}

func TestRemoteLinksTellAConfluencePageFromAWebLink(t *testing.T) {
	t.Parallel()

	// Arrange
	client, _ := remoteLinksServer(t)

	// Act
	links, err := client.RemoteLinks(t.Context(), "OPS-1")

	// Assert
	want := []jira.RemoteLink{
		{
			Kind: jira.LinkConfluencePage, Title: "Login design", Summary: "How sign-in works",
			URL: "https://wiki.example.com/pages/viewpage.action?pageId=983041", PageID: "983041",
		},
		{Kind: jira.LinkWeb, Title: "Incident 7", URL: "https://status.example.com/incident/7"},
	}
	if err != nil || len(links) != len(want) || links[0] != want[0] || links[1] != want[1] {
		t.Errorf("RemoteLinks = %+v, %v; want %+v", links, err, want)
	}
}

// liveRemoteLinkBody is the answer a Data Center Jira gave for an issue a
// Confluence page mentions, its host, ids and title replaced: the
// relationship Jira writes for a mention, a summary of null, an empty icon
// and a status, none of which the page needs.
const liveRemoteLinkBody = `[{"id":1,` +
	`"self":"https://jira.example.com/rest/api/2/issue/OPS-1/remotelink/123",` +
	`"globalId":"appId=53cb06de-e618-4ff0-831a-ef056210500d&pageId=123",` +
	`"application":{"type":"com.atlassian.confluence","name":"Confluence"},` +
	`"relationship":"mentioned in",` +
	`"object":{"url":"https://wiki.example.com/pages/viewpage.action?pageId=123",` +
	`"title":"Rollout notes","summary":null,"icon":{},"status":{"resolved":null,"icon":{}}}}]`

func TestRemoteLinksReadThePageALiveDataCenterNamed(t *testing.T) {
	t.Parallel()

	// Arrange
	client := serve(t, answer(liveRemoteLinkBody, "fred"))

	// Act
	links, err := client.RemoteLinks(t.Context(), "OPS-1")

	// Assert
	want := jira.RemoteLink{
		Kind: jira.LinkConfluencePage, Title: "Rollout notes",
		URL: "https://wiki.example.com/pages/viewpage.action?pageId=123", PageID: "123",
	}
	if err != nil || len(links) != 1 || links[0] != want {
		t.Errorf("RemoteLinks = %+v, %v; want [%+v]", links, err, want)
	}
}

func TestRemoteLinksDropALinkThatIsNotHTTP(t *testing.T) {
	t.Parallel()

	// Arrange
	client, _ := remoteLinksServer(t)

	// Act
	links, err := client.RemoteLinks(t.Context(), "OPS-1")

	// Assert
	for _, link := range links {
		if link.Title == "Click me" || link.Title == "Nowhere" {
			t.Errorf("RemoteLinks kept %+v (err %v), want only http and https addresses", link, err)
		}
	}
}

func TestRemoteLinksAskTheEscapedIssuesRemoteLinks(t *testing.T) {
	t.Parallel()

	// Arrange
	client, asked := remoteLinksServer(t)

	// Act
	_, err := client.RemoteLinks(t.Context(), "OPS-1/../x")

	// Assert
	if got := asked.Load(); err != nil || got != "GET /rest/api/2/issue/OPS-1%2F..%2Fx/remotelink" {
		t.Errorf("asked %v (err %v), want the escaped key's remote links", got, err)
	}
}

func TestRemoteLinksJiraRefusesSayWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	client := serve(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
	})

	// Act
	_, err := client.RemoteLinks(t.Context(), "OPS-404")

	// Assert
	if err == nil {
		t.Error("RemoteLinks of an issue Jira does not have = nil error, want one")
	}
}

// oddLinksBody holds a plain http link, a Confluence link whose global id
// cannot be read, an address that is no URL at all, and an FTP one.
const oddLinksBody = `[` +
	`{"object":{"url":"http://intranet.example.com/runbook","title":"Runbook"}},` +
	`{"globalId":"pageId=%zz","application":{"type":"com.atlassian.confluence"},` +
	`"object":{"url":"HTTPS://wiki.example.com/x","title":"Moved page"}},` +
	`{"object":{"url":"http://[::1","title":"Broken"}},` +
	`{"object":{"url":"ftp://files.example.com/build.tar","title":"Build"}}` +
	`]`

func TestRemoteLinksKeepAPlainHTTPLinkAndAPageWithNoID(t *testing.T) {
	t.Parallel()

	// Arrange
	client := serve(t, answer(oddLinksBody, "fred"))

	// Act
	links, err := client.RemoteLinks(t.Context(), "OPS-1")

	// Assert
	want := []jira.RemoteLink{
		{Kind: jira.LinkWeb, Title: "Runbook", URL: "http://intranet.example.com/runbook"},
		{Kind: jira.LinkConfluencePage, Title: "Moved page", URL: "HTTPS://wiki.example.com/x"},
	}
	if err != nil || len(links) != len(want) || links[0] != want[0] || links[1] != want[1] {
		t.Errorf("RemoteLinks = %+v, %v; want %+v", links, err, want)
	}
}

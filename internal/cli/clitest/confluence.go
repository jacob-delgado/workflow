// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package clitest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// ConfluenceToken is the token a test's configuration keeps for its fake
// Confluence, which no output may carry.
const ConfluenceToken = "confluence-token-for-tests"

// The answers a fake Confluence gives, as Data Center 10 shapes them.
const (
	// ConfluenceUser is whom the token signs in as.
	ConfluenceUser = `{"type":"known","username":"ana","displayName":"Ana Example"}`
	// ConfluenceAnonymous is the answer to a token Confluence did not take.
	ConfluenceAnonymous = `{"type":"anonymous","displayName":"Anonymous"}`
	// ConfluenceSearch is one page of a search, two hits, with more after.
	ConfluenceSearch = `{"results":[` +
		`{"id":"98305","type":"page","title":"Deploy runbook","space":{"key":"DOCS","name":"Documentation"},` +
		`"version":{"number":7,"when":"2026-11-02T10:15:30.000Z"},"_links":{"webui":"/display/DOCS/Deploy+runbook"}},` +
		`{"id":"98311","type":"blogpost","title":"We moved","space":{"key":"DOCS","name":"Documentation"},` +
		`"version":{"number":1,"when":"2026-10-30T08:00:00.000Z"},"_links":{"webui":"/pages/viewpage.action?pageId=98311"}}` +
		`],"_links":{"next":"/rest/api/content/search?next=true&cursor=abc123&limit=2"}}`
	// ConfluencePage is the page 98305, its storage format beside it.
	ConfluencePage = `{"id":"98305","type":"page","title":"Deploy runbook",` +
		`"space":{"key":"DOCS","name":"Documentation"},"version":{"number":7,"when":"2026-11-02T10:15:30.000Z"},` +
		`"body":{"storage":{"value":"<h1>Deploy</h1><p>Run <code>make deploy</code>.</p>"}},` +
		`"_links":{"webui":"/pages/viewpage.action?pageId=98305"}}`
	// ConfluenceTitled is the one page a title names.
	ConfluenceTitled = `{"results":[{"id":"98305","type":"page","title":"Deploy runbook"}]}`
)

// ConfluenceFake is a Confluence a test reaches at URL: it answers each
// path with the body the test gave it, every request with Status, and
// keeps every path it was asked, with its query.
type ConfluenceFake struct {
	URL    string
	Status int

	mu     sync.Mutex
	asked  []string
	bodies map[string]string
}

// ConfluenceServer is a fake Confluence answering status, and with the
// bodies given, by the API's path under the address: user/current, a
// search, a page by its id and pages by their title, the defaults above.
func ConfluenceServer(t *testing.T, status int) *ConfluenceFake {
	t.Helper()

	fake := &ConfluenceFake{Status: status, bodies: map[string]string{
		"/rest/api/user/current":    ConfluenceUser,
		"/rest/api/content/search":  ConfluenceSearch,
		"/rest/api/content/98305":   ConfluencePage,
		"/rest/api/content":         ConfluenceTitled,
		"/rest/api/content/98311":   strings.Replace(ConfluencePage, `"type":"page"`, `"type":"blogpost"`, 1),
		"/rest/api/content/4242424": `{"statusCode":404,"message":"No content found with id: ContentId{id=4242424}"}`,
	}}

	server := httptest.NewServer(http.HandlerFunc(fake.answer))
	t.Cleanup(server.Close)
	fake.URL = server.URL

	return fake
}

// WorkingConfluence is a Confluence that takes the token, its address.
func WorkingConfluence(t *testing.T) string {
	t.Helper()

	return ConfluenceServer(t, http.StatusOK).URL
}

// Answer sets the body the fake answers path with.
func (f *ConfluenceFake) Answer(path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.bodies[path] = body
}

// Asked is every path the fake was asked, each with its query, in order.
func (f *ConfluenceFake) Asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.asked...)
}

// answer answers a request with the body its path was given, 404 where
// none was, and records it.
func (f *ConfluenceFake) answer(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	f.asked = append(f.asked, request.URL.RequestURI())
	body, known := f.bodies[request.URL.Path]
	status := f.Status
	f.mu.Unlock()

	writer.Header().Set("Content-Type", "application/json")

	switch {
	case request.Header.Get("Authorization") != "Bearer "+ConfluenceToken:
		writer.WriteHeader(http.StatusUnauthorized)
	case !known || strings.Contains(body, `"statusCode":404`):
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte(body))
	default:
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(body))
	}
}

// WithConfluence is a configuration reaching Confluence at address with
// ConfluenceToken in the file, and a webhook doctor never posts to.
func WithConfluence(address string) string {
	return `{"confluence": {"base_url": "` + address + `", "token": "` + ConfluenceToken + `"}, ` + SlackWebhook + `}`
}

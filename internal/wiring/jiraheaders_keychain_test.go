// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// Where a keychain keeps credentials, each jira.headers value sent is the
// keychain item for Jira's address and the header's name alone: a value the
// file holds is never sent.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
)

// The gateway header the tests send, and its values: the keychain's and the
// file's.
const (
	gatewayHeader  = "X-Gateway"
	itemGateway    = "item-gateway-value-1111"
	fileGateway    = "file-gateway-value-2222"
	itemJiraBearer = "item-jira-token-3333"
)

// gatewayHeard is a Jira that answers every search with none, hearing the
// gateway header each request carried.
type gatewayHeard struct {
	lock  sync.Mutex
	heard []string
}

// start serves the Jira until the test ends, and is its address.
func (g *gatewayHeard) start(t *testing.T) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		g.lock.Lock()
		g.heard = append(g.heard, request.Header.Get(gatewayHeader))
		g.lock.Unlock()

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"total":0,"issues":[]}`))
	}))
	t.Cleanup(server.Close)

	return server.URL
}

// sent is every gateway header value the Jira heard.
func (g *gatewayHeard) sent() []string {
	g.lock.Lock()
	defer g.lock.Unlock()

	return append([]string(nil), g.heard...)
}

// gatewayed is a Jira at address whose file sends the gateway header with
// its own value.
func gatewayed(address string) config.Config {
	cfg := config.Default()
	cfg.Jira.BaseURL = address
	cfg.Jira.Headers = map[string]config.Secret{"x-gateway": fileGateway}

	return cfg
}

func TestJiraHeadersUnderTheKeychainSendTheItemsValues(t *testing.T) {
	t.Parallel()

	// Arrange
	var jiraHeard gatewayHeard

	address := jiraHeard.start(t)
	_, system := macOSHolding(map[string]string{
		"workflow-jira " + address:                       itemJiraBearer,
		"workflow-jira-header " + address + " X-Gateway": itemGateway,
	})
	deps, _ := keeping(processEnvironment(), system).Deps(t.Context(), gatewayed(address), onOrigin(t.TempDir(), ""), nil)

	// Act
	_, err := deps.Jira.Search(t.Context(), "assignee = currentUser()", 0)

	// Assert
	if sent := jiraHeard.sent(); err != nil || len(sent) == 0 || sent[0] != itemGateway {
		t.Errorf("Search = %v, Jira heard %s %q; want the keychain item's value alone", err, gatewayHeader, sent)
	}
}

func TestAJiraHeaderTheKeychainKeepsNoneOfSendsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	var jiraHeard gatewayHeard

	address := jiraHeard.start(t)
	_, system := macOSHolding(map[string]string{"workflow-jira " + address: itemJiraBearer})
	deps, _ := keeping(processEnvironment(), system).Deps(t.Context(), gatewayed(address), onOrigin(t.TempDir(), ""), nil)

	// Act
	_, err := deps.Jira.Search(t.Context(), "assignee = currentUser()", 0)

	// Assert
	if !errors.Is(err, jira.ErrNoCredential) ||
		!strings.Contains(err.Error(), "workflow secret set jira-header X-Gateway") || len(jiraHeard.sent()) != 0 {
		t.Errorf("Search = %v, Jira heard %q; want no credential, saying how to keep the header, nothing sent",
			err, jiraHeard.sent())
	}
}

func TestAJiraWithNoHeadersUnderTheKeychainAsksForNone(t *testing.T) {
	t.Parallel()

	// Arrange
	var jiraHeard gatewayHeard

	address := jiraHeard.start(t)
	held, system := macOSHolding(map[string]string{"workflow-jira " + address: itemJiraBearer})
	cfg := gatewayed(address)
	cfg.Jira.Headers = nil
	deps, _ := keeping(processEnvironment(), system).Deps(t.Context(), cfg, onOrigin(t.TempDir(), ""), nil)

	// Act
	_, err := deps.Jira.Search(t.Context(), "assignee = currentUser()", 0)

	// Assert
	if asked := held.services(); err != nil || len(asked) != 1 || len(jiraHeard.sent()) == 0 {
		t.Errorf("Search = %v, the keychain asked for %q; want the token's item alone, and Jira asked", err, asked)
	}
}

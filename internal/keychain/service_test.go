// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

// What an item is named: the service each credential is kept under, which
// names its address, and that a name holding a control character never
// reaches security.

import (
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
)

func TestEachJiraAddressNamesAnItemOfItsOwn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		base string
		want keychain.Service
	}{
		"an address":                {base: "https://jira.example.com", want: jiraItem},
		"another address":           {base: "https://jira.other.example", want: "workflow-jira https://jira.other.example"},
		"an address with a path":    {base: "https://example.com/jira", want: "workflow-jira https://example.com/jira"},
		"the same address, slashed": {base: "https://jira.example.com//", want: jiraItem},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := keychain.JiraToken(tt.base)

			// Assert
			if got != tt.want {
				t.Errorf("JiraToken(%q) = %q, want %q", tt.base, got, tt.want)
			}
		})
	}
}

func TestTheConfluenceItemIsNamedForTheAddressWithoutTrailingSlashes(t *testing.T) {
	t.Parallel()

	// Act
	got := keychain.ConfluenceToken("https://wiki.example.com/confluence//")

	// Assert
	if got != "workflow-confluence https://wiki.example.com/confluence" {
		t.Errorf("ConfluenceToken = %q, want the address without its trailing slashes", got)
	}
}

// A name is refused whatever is asked of its item, not only a store.
func TestReadOfAnItemNamedWithAControlCharacterRunsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	item := itemOn(t, onMacOS(recordingRunner(&runs, nil), failedLookup, loginName), keychain.Slack+"\x1b[2J")

	// Act
	_, err := item.Read(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrNameNotPrintable) || len(runs) != 0 {
		t.Errorf("read = %v after %d runs; want ErrNameNotPrintable and security never run", err, len(runs))
	}
}

func TestAForgeTokensItemIsNamedForItsHost(t *testing.T) {
	t.Parallel()

	// Act
	service := keychain.ForgeToken("github.example.com")

	// Assert
	if service != "workflow-forge github.example.com" {
		t.Errorf("ForgeToken = %q, want workflow-forge and the host", service)
	}
}

func TestAWebhooksItemIsNamedForItsName(t *testing.T) {
	t.Parallel()

	// Act
	service := keychain.Webhook("team releases")

	// Assert
	if service != "workflow-webhook team releases" {
		t.Errorf("Webhook = %q, want workflow-webhook and the name", service)
	}
}

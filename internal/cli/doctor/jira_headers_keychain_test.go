// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

// Where a keychain keeps credentials, doctor --online asks Jira with the
// jira.headers values the keychain items for its address keep, as every
// command does, never the file's.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// The header a gateway in front of Jira asks for, and the value its item
// keeps.
const (
	gatewayHeader = "X-Gateway"
	gatewayValue  = "gateway-value-kept-4444"
)

// keychainHolding is a Mac whose keychain holds each of items, by name, and
// nothing else: security answers a read of one with its value, and any other
// as an item it does not keep.
func keychainHolding(t *testing.T, items map[string]string) keychain.Platform {
	t.Helper()

	const itemNotFound = 44

	platform := macOS(t)
	platform.Run = func(_ context.Context, program proc.Command, _ []byte) ([]byte, error) {
		at := slices.Index(program.Args, "-s")

		value, held := items[program.Args[min(at+1, len(program.Args)-1)]]
		if program.Args[0] != "find-generic-password" || at < 0 || !held {
			return nil, &proc.ExitError{Program: program.Name, Code: itemNotFound}
		}

		return []byte(value + "\n"), nil
	}

	return platform
}

// gatewayJira is a Jira of the test's own that answers doctor's question,
// keeping the X-Gateway value each request carried.
func gatewayJira(t *testing.T) (func() []string, string) {
	t.Helper()

	var (
		lock  sync.Mutex
		heard []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		lock.Lock()

		heard = append(heard, request.Header.Get(gatewayHeader))
		lock.Unlock()

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(clitest.JiraFixture))
	}))
	t.Cleanup(server.Close)

	carried := func() []string {
		lock.Lock()
		defer lock.Unlock()

		return slices.Clone(heard)
	}

	return carried, server.URL
}

// gatewayPlace is a home whose file names a Jira at url behind a gateway,
// with the header's value left to the keychain, on a Mac whose keychain
// holds items.
func gatewayPlace(t *testing.T, url string, items map[string]string) clitest.Place {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"base_url": "`+url+`", "headers": {"`+gatewayHeader+`": ""}}}`)

	return clitest.Place{Dir: t.TempDir(), Home: home, Keychain: keychainHolding(t, items)}
}

func TestDoctorOnlineSendsTheJiraHeaderTheKeychainKeeps(t *testing.T) {
	t.Parallel()

	// Arrange
	carried, url := gatewayJira(t)
	where := gatewayPlace(t, url, map[string]string{
		string(keychain.JiraToken(url)):                 "jira-token-kept-3333",
		string(keychain.JiraHeader(url, gatewayHeader)): gatewayValue,
	})

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	heard := carried()
	if len(heard) == 0 || slices.ContainsFunc(heard, func(sent string) bool { return sent != gatewayValue }) {
		t.Errorf("Jira heard %s %q; want the value its item keeps on every request:\n%s",
			gatewayHeader, heard, printed.Stdout)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, gatewayValue) {
		t.Errorf("doctor showed the header's value:\n%s", printed.Stdout+printed.Stderr)
	}
}

func TestDoctorOnlineSaysHowToKeepAJiraHeaderTheKeychainDoesNot(t *testing.T) {
	t.Parallel()

	// Arrange
	carried, url := gatewayJira(t)
	where := gatewayPlace(t, url, map[string]string{string(keychain.JiraToken(url)): "jira-token-kept-3333"})

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor", "--online")

	// Assert
	want := "keep one with `workflow secret set jira-header " + gatewayHeader + "`"
	if row := credentialRow(printed.Stdout, "jira"); !strings.Contains(row, want) || len(carried()) != 0 {
		t.Errorf("doctor's jira row = %q after %d requests to Jira; want %q, Jira unasked:\n%s",
			row, len(carried()), want, printed.Stdout)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// Where a keychain keeps credentials, the forge token is the keychain item
// for the forge's host alone: GitHub's and GitLab's variables, gh's login,
// forge.token and forge.cli are never read or run.

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// errProgramNotFound is a program no PATH holds.
var errProgramNotFound = errors.New("not found")

// itemForgeToken is the forge token the keychain's item keeps.
const itemForgeToken = "item-forge-token-1111"

// everyForgeSource is forge settings naming a token of their own and routing
// the forge through its CLI.
func everyForgeSource() config.Forge {
	return config.Forge{Token: "file-forge-token-2222", CLI: true}
}

// forgeAsking is an environment over system whose every variable is set and
// whose every program, gh among them, fails the test as it is looked for.
func forgeAsking(t *testing.T, system keychain.Memo) wiring.Environment {
	t.Helper()

	return wiring.Environment{
		Getenv:   func(name string) string { return "variable-forge-token-of-" + name },
		Keychain: system,
		LookPath: func(name string) (string, error) {
			t.Errorf("looked for %s on PATH", name)

			return "", errProgramNotFound
		},
	}
}

func TestReachForgeUnderTheKeychainCarriesTheItemsTokenAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	held, system := macOSHolding(map[string]string{"workflow-forge github.com": itemForgeToken})
	process := forgeAsking(t, system)

	// Act
	access, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if err != nil || access.Token.Secret() != itemForgeToken {
		t.Fatalf("ReachForge = %v, carrying %v; want the keychain item's token", err, access.Token)
	}

	if want := "token from the keychain item workflow-forge github.com"; access.Via != want {
		t.Errorf("ReachForge says %q, want %q", access.Via, want)
	}

	if asked := held.services(); len(asked) != 1 || asked[0] != "workflow-forge github.com" {
		t.Errorf("the keychain was asked for %q, want the forge's host's item alone", asked)
	}
}

func TestReachForgeUnderTheKeychainWithNoItemSaysHowToKeepOne(t *testing.T) {
	t.Parallel()

	// Arrange
	_, system := macOSHolding(map[string]string{})
	process := forgeAsking(t, system)

	// Act
	_, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if !errors.Is(err, forge.ErrNoToken) || !strings.Contains(err.Error(), forge.KeychainSource("github.com")) {
		t.Errorf("ReachForge = %v, want ErrNoToken saying %s", err, forge.KeychainSource("github.com"))
	}
}

func TestATypedForgeTokenIsKeptInTheItemForItsHost(t *testing.T) {
	t.Parallel()

	// Arrange
	security := &fakeSecurity{}
	keep := keeping(placing(t), onMacOS(security)).SecretsKeeper(t.Context())

	// Act
	err := keep(t.Context(), []config.TypedSecret{
		{Key: config.KeyForgeToken, Address: "GitHub.Example.com", Secret: "typed-forge-token"},
	})

	// Assert
	if err != nil || !strings.Contains(security.stored, `-s "workflow-forge github.example.com"`) ||
		security.held() != "typed-forge-token" {
		t.Errorf("keep = %v, stored %q; want the token kept in the host's item", err, security.held())
	}
}

func TestReachForgeUnderAKeychainThatCannotBeReadSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	process := forgeAsking(t, onMacOSRunning(refusingEveryStore))

	// Act
	_, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if errors.Is(err, forge.ErrNoToken) || !strings.Contains(err.Error(), "reading the forge token") {
		t.Errorf("ReachForge = %v, want the keychain's failure to read, no missing token", err)
	}
}

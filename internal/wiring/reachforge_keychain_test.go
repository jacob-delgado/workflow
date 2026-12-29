// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// Where a keychain keeps credentials, the forge token is the keychain item
// for the forge's host alone: GitHub's and GitLab's variables, `gh auth
// token` and forge.token are never read or run. With no item for the host,
// or with forge.cli on, the forge's own CLI carries the requests with its
// own login, where it is installed, and no token is read at all.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// errProgramNotFound is a program no PATH holds.
var errProgramNotFound = errors.New("not found")

// itemForgeToken is the forge token the keychain's item keeps, and
// githubItem the item it keeps it in, github.com's.
const (
	itemForgeToken = "item-forge-token-1111"
	githubItem     = "workflow-forge github.com"
)

// everyForgeSource is forge settings naming a token of their own and routing
// the forge through its CLI.
func everyForgeSource() config.Forge {
	return config.Forge{Token: "file-forge-token-2222", CLI: true}
}

// forgeAsking is an environment over system whose every variable is set and
// whose PATH holds installed alone, none of which is ever run.
func forgeAsking(system keychain.Memo, installed ...string) wiring.Environment {
	return wiring.Environment{
		Getenv:   func(name string) string { return "variable-forge-token-of-" + name },
		Keychain: system,
		LookPath: func(name string) (string, error) {
			if slices.Contains(installed, name) {
				return "/usr/local/bin/" + name, nil
			}

			return "", errProgramNotFound
		},
	}
}

func TestReachForgeUnderTheKeychainCarriesTheItemsTokenAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	held, system := macOSHolding(map[string]string{githubItem: itemForgeToken})
	process := forgeAsking(system)

	// Act
	access, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if err != nil || access.Token.Secret() != itemForgeToken {
		t.Fatalf("ReachForge = %v, carrying %v; want the keychain item's token", err, access.Token)
	}

	if want := "token from the keychain item workflow-forge github.com"; access.Via != want {
		t.Errorf("ReachForge says %q, want %q", access.Via, want)
	}

	if asked := held.services(); len(asked) != 1 || asked[0] != githubItem {
		t.Errorf("the keychain was asked for %q, want the forge's host's item alone", asked)
	}
}

func TestReachForgeUnderTheKeychainWithNoItemSaysHowToKeepOne(t *testing.T) {
	t.Parallel()

	// Arrange
	_, system := macOSHolding(map[string]string{})
	process := forgeAsking(system)

	// Act
	_, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if !errors.Is(err, forge.ErrNoToken) || !strings.Contains(err.Error(), "or install gh and run `gh auth login`") {
		t.Errorf("ReachForge = %v, want ErrNoToken saying how to keep one, or sign gh in", err)
	}
}

func TestReachForgeUnderTheKeychainWithNoItemGoesThroughTheForgesCLI(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		repo    forge.Repo
		base    string
		program string
	}{
		"GitHub": {repo: githubOwnerRepo(), base: githubAPI, program: "gh"},
		"GitLab": {repo: gitlabOwnerRepo(), base: gitlabAPI, program: glabProgram},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			_, system := macOSHolding(map[string]string{})
			process := forgeAsking(system, tt.program)

			// Act
			access, err := process.ReachForge(t.Context(), config.Forge{}, tt.repo, tt.base, overHTTP())

			// Assert
			if want := "through " + tt.program + "'s own login"; err != nil || access.Via != want {
				t.Fatalf("ReachForge = %v, saying %q; want %q", err, access.Via, want)
			}

			if access.Through != tt.program || strings.Contains(access.Token.Secret(), "variable-forge-token") {
				t.Errorf("ReachForge went through %q carrying a token of the environment's; want %s and none",
					access.Through, tt.program)
			}
		})
	}
}

func TestReachForgeUnderTheKeychainGoesThroughTheCLIForgeCLITurnsOn(t *testing.T) {
	t.Parallel()

	// Arrange
	// An SSO gateway lets through only what the forge's CLI signs, so a token
	// kept is not what the requests should carry.
	held, system := macOSHolding(map[string]string{githubItem: itemForgeToken})
	process := forgeAsking(system, "gh")

	// Act
	access, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if err != nil || access.Through != "gh" || access.Token.Secret() == itemForgeToken {
		t.Errorf("ReachForge = %v, through %q carrying %v; want gh's own login, no token", err, access.Through, access.Token)
	}

	if asked := held.services(); len(asked) != 0 {
		t.Errorf("the keychain was asked for %q, want nothing: gh carries its own login", asked)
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
	process := forgeAsking(onMacOSRunning(refusingEveryStore))

	// Act
	_, err := process.ReachForge(t.Context(), everyForgeSource(), githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if errors.Is(err, forge.ErrNoToken) || !strings.Contains(err.Error(), "reading the forge token") {
		t.Errorf("ReachForge = %v, want the keychain's failure to read, no missing token", err)
	}
}

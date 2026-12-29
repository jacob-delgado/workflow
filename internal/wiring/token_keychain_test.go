// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// The keychain keeps a Jira token for each address, so a repository whose
// file points Jira somewhere else reads the token kept for that address and
// never the one kept for the home file's. These tests run as macOS would, over
// a fake security, so no test reads the keychain of the machine it runs on.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// The two Jira addresses, the keychain items they name, and the tokens kept
// for each.
const (
	homeJira       = "https://jira.example.com"
	secondJira     = "https://jira.other.example"
	homeItem       = "workflow-jira " + homeJira
	secondItem     = "workflow-jira " + secondJira
	homeToken      = "home-keychain-token-1111"
	secondToken    = "second-keychain-token-2222"
	homeFileToken  = "home-file-token-3333"
	itemNotFound   = 44
	unreadableItem = 51
)

// securityProgram is the program the keychain runs.
const securityProgram = "security"

// notKept is security's answer to a read or a delete of an item it does
// not keep.
func notKept() error {
	return &proc.ExitError{Program: securityProgram, Code: itemNotFound, Stderr: "could not be found"}
}

// keychainHolding is macOS's security as a read drives it: it answers
// find-generic-password with the token kept under the service asked for, and
// remembers each service asked.
type keychainHolding struct {
	lock   sync.Mutex
	tokens map[string]string
	asked  []string
}

// run answers find-generic-password -a account -s service -w.
func (k *keychainHolding) run(_ context.Context, program proc.Command, _ []byte) ([]byte, error) {
	k.lock.Lock()
	defer k.lock.Unlock()

	service := program.Args[slices.Index(program.Args, "-s")+1]
	k.asked = append(k.asked, service)

	token, kept := k.tokens[service]
	if !kept {
		return nil, notKept()
	}

	return []byte(token + "\n"), nil
}

// keep puts token in the item named service, as a save from Settings does.
func (k *keychainHolding) keep(service, token string) {
	k.lock.Lock()
	defer k.lock.Unlock()

	k.tokens[service] = token
}

// services are the items asked for, in order.
func (k *keychainHolding) services() []string {
	k.lock.Lock()
	defer k.lock.Unlock()

	return slices.Clone(k.asked)
}

// macOSHolding is the keychain macOS has, holding tokens.
func macOSHolding(tokens map[string]string) (*keychainHolding, keychain.Memo) {
	held := &keychainHolding{tokens: tokens}

	return held, onMacOSRunning(held.run)
}

// writeConfig writes contents to a configuration file in a directory of its
// own.
func writeConfig(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), config.FileName)
	write(t, path, contents, config.FileMode)

	return path
}

// movedJira is the Jira settings in effect where a repository's file points
// Jira at the second address, over a home file that holds a token of its own.
func movedJira(t *testing.T) config.Jira {
	t.Helper()

	home := writeConfig(t, `{"jira": {"base_url": "`+homeJira+`", "token": "`+homeFileToken+`"}}`)
	repo := writeConfig(t, `{"jira": {"base_url": "`+secondJira+`"}}`)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: home, Repo: repo})
	if err != nil {
		t.Fatalf("loading the layers: %v", err)
	}

	return cfg.Jira
}

func TestTheHomeTokenIsNeverSentToASecondAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	held, system := macOSHolding(map[string]string{homeItem: homeToken})

	// Act
	token, _, err := keeping(processEnvironment(), system).ResolveToken(t.Context(), movedJira(t))

	// Assert
	if !errors.Is(err, keychain.ErrNotStored) || token != "" {
		t.Errorf("ResolveToken = %q, %v; want no token, the keychain holding none for the second address",
			token, err)
	}

	if asked := held.services(); !slices.Equal(asked, []string{secondItem}) {
		t.Errorf("the keychain was asked for %q, want only the second address's item", asked)
	}
}

func TestASecondAddressReadsTheTokenKeptForIt(t *testing.T) {
	t.Parallel()

	// Arrange
	_, system := macOSHolding(map[string]string{homeItem: homeToken, secondItem: secondToken})

	// Act
	token, source, err := keeping(processEnvironment(), system).ResolveToken(t.Context(), movedJira(t))

	// Assert
	if err != nil || token != secondToken {
		t.Errorf("ResolveToken = %q, %v; want the token kept for the second address", token, err)
	}

	if said := source.String(); !strings.Contains(said, "keychain") || !strings.Contains(said, secondJira) {
		t.Errorf("the token's source is %q, want the keychain item for the second address named", source)
	}
}

func TestResolveTokenUnderAKeychainReadsTheItemAlone(t *testing.T) {
	t.Parallel()

	cases := map[string]config.Jira{
		"over the file's token": {BaseURL: homeJira, Token: homeFileToken},
		"over a command":        {BaseURL: homeJira, TokenCommand: failingCommand},
		"over a variable":       {BaseURL: homeJira, TokenEnv: "HOME"},
	}

	for name, settings := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			_, system := macOSHolding(map[string]string{homeItem: homeToken})

			// Act
			token, origin, err := keeping(processEnvironment(), system).ResolveToken(t.Context(), settings)

			// Assert
			if err != nil || token.Reveal() != homeToken || origin.Source != credentials.SourceKeychainItem {
				t.Errorf("ResolveToken = %q from %s, %v; want the keychain item's token alone", token, origin, err)
			}
		})
	}
}

func TestWithoutAKeychainNoItemIsAsked(t *testing.T) {
	t.Parallel()

	// Arrange
	held := &keychainHolding{tokens: map[string]string{homeItem: homeToken}}
	elsewhere := keychain.Remembered(keychain.Platform{GOOS: noKeychainOS, Run: held.run, Getenv: os.Getenv})
	process := keeping(processEnvironment(), elsewhere)

	// Act
	token, origin, err := process.ResolveToken(t.Context(), config.Jira{BaseURL: homeJira})

	// Assert
	if err != nil || token != "" || origin.Source != credentials.SourceNone || len(held.services()) != 0 {
		t.Errorf("ResolveToken = %q from %s, %v after asking %q; want no token, asking nothing",
			token, origin, err, held.services())
	}
}

func TestAnUnreadableKeychainItemIsToldWithoutWhatSecurityPrinted(t *testing.T) {
	t.Parallel()

	// Arrange
	printed := func(context.Context, proc.Command, []byte) ([]byte, error) {
		return nil, &proc.ExitError{Program: securityProgram, Code: unreadableItem, Stderr: "SECRET-VALUE nearby"}
	}
	process := keeping(processEnvironment(), onMacOSRunning(printed))

	// Act
	_, _, err := process.ResolveToken(t.Context(), config.Jira{BaseURL: homeJira})

	// Assert
	if err == nil || strings.Contains(err.Error(), "SECRET-VALUE") {
		t.Errorf("ResolveToken = %v, want the failure told without what security printed", err)
	}
}

func TestATokenKeptInTheKeychainGoesToTheItemNamed(t *testing.T) {
	t.Parallel()

	// Arrange
	security := &fakeSecurity{}
	keep := keeping(processEnvironment(), onMacOS(security)).Keeper(t.Context())

	// Act
	err := keep(t.Context(), secondItem, secondToken)

	// Assert
	if err != nil || security.held() != secondToken || !strings.Contains(security.line(), `-s "`+secondItem+`"`) {
		t.Errorf("keep = %v, the keychain holds the token %t in %q; want it under the item named",
			err, security.held() == secondToken, security.line())
	}
}

func TestATokenIsKeptUnderTheAccountTheKeychainLooksUp(t *testing.T) {
	t.Parallel()

	// Arrange
	security := &fakeSecurity{}
	keep := keeping(processEnvironment(), onMacOS(security)).Keeper(t.Context())

	// Act
	err := keep(t.Context(), secondItem, secondToken)

	// Assert
	if err != nil || !strings.Contains(security.line(), `-a "`+keychainAccount+`"`) {
		t.Errorf("keep = %v, security handed %q; want the token kept under the account %q",
			err, security.line(), keychainAccount)
	}
}

func TestNoKeeperIsGivenWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Act
	elsewhere := keychain.Platform{GOOS: noKeychainOS, Run: (&fakeSecurity{}).run, Getenv: os.Getenv}
	keep := keeping(processEnvironment(), keychain.Remembered(elsewhere)).Keeper(t.Context())

	// Assert
	if keep != nil {
		t.Error("a keeper is given where there is no keychain, want none")
	}
}

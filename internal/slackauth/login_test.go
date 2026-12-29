// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth_test

// A login keeps the app a user token is for beside its secrets: in the file
// that keeps them, or, where the keychain keeps them, in the home file every
// directory reads, as every directory reads the keychain.

import (
	"context"
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/slackauth"
)

// errSecurityRefused is security refusing to keep anything.
var errSecurityRefused = errors.New("security refused")

// sectionKey is the repository whose section the home files here hold.
const sectionKey config.RepoKey = "github.com/acme/api"

// homeWithSection is a home file holding nothing at its top level, with a
// repository's section naming only a channel.
func homeWithSection(t *testing.T) string {
	t.Helper()

	return configFile(t, `{"repositories": {"`+string(sectionKey)+`": {"messaging": {"channel": "#dev"}}}}`)
}

// refusingKeychain is a macOS keychain item whose security refuses to keep
// anything.
func refusingKeychain(t *testing.T) keychain.Item {
	t.Helper()

	refusing := func(context.Context, proc.Command, []byte) ([]byte, error) { return nil, errSecurityRefused }

	return keychainItem(t, macOSRunning(refusing))
}

// messagingIn is the messaging block the top level of the file at path holds.
func messagingIn(t *testing.T, path string) config.Messaging {
	t.Helper()

	return fileAt(t, path).Messaging
}

// fileAt is the file at path, as it is written.
func fileAt(t *testing.T, path string) config.File {
	t.Helper()

	file, _, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return file
}

func TestAFileLoginNamesTheAppBesideThePairItKeeps(t *testing.T) {
	t.Parallel()

	// Arrange
	path := homeWithSection(t)
	pair := pairExpiringIn(0)

	// Act
	err := slackauth.FileStore(config.SaveLocks{}, path).KeepLogin(t.Context(), clientID, pair)

	// Assert
	file := fileAt(t, path)

	home, section := file.Messaging, file.Repositories[sectionKey].Messaging
	if err != nil || home.ClientID != clientID || home.Kind != config.KindSlack ||
		home.RefreshToken != pair.RefreshToken || section.Channel != "#dev" {
		t.Errorf("KeepLogin = %v; the top level names %q (%s) holding the pair %t, the section's channel is %q; "+
			"want the app and the pair together at the top level, and the section as it was", err, home.ClientID,
			home.Kind, home.RefreshToken == pair.RefreshToken, section.Channel)
	}
}

func TestAKeychainLoginNamesTheAppInTheHomeFile(t *testing.T) {
	t.Parallel()

	// Arrange
	path := homeWithSection(t)
	store := slackauth.KeychainStore(emptyKeychain(t), config.SaveLocks{}, path)
	pair := pairExpiringIn(0)

	// Act
	err := store.KeepLogin(t.Context(), clientID, pair)

	// Assert
	kept, loadErr := store.Load(t.Context())
	home := messagingIn(t, path)

	if err != nil || loadErr != nil || kept != pair || home.ClientID != clientID || home.HoldsUserTokenSecrets() {
		t.Errorf("KeepLogin = %v, the keychain holds the pair %t (%v), the home file names %q holding secrets %t; "+
			"want the pair in the keychain and the app alone at home", err, kept == pair, loadErr, home.ClientID,
			home.HoldsUserTokenSecrets())
	}
}

func TestAKeychainLoginTheKeychainRefusesNamesNoApp(t *testing.T) {
	t.Parallel()

	// Arrange
	path := homeWithSection(t)
	item := refusingKeychain(t)

	// Act
	err := slackauth.KeychainStore(item, config.SaveLocks{}, path).KeepLogin(t.Context(), clientID, pairExpiringIn(0))

	// Assert
	if !errors.Is(err, slackauth.ErrNotKept) || messagingIn(t, path).ClientID != "" {
		t.Errorf("KeepLogin = %v, the home file names %q; want ErrNotKept and no app named",
			err, messagingIn(t, path).ClientID)
	}
}

func TestALoginOverAStoreOfItsOwnKeepsThePair(t *testing.T) {
	t.Parallel()

	// Arrange
	held := &memory{}
	pair := pairExpiringIn(0)

	// Act
	err := held.store().KeepLogin(t.Context(), clientID, pair)

	// Assert
	if err != nil || held.held != pair {
		t.Errorf("KeepLogin = %v, holding %+v; want the pair kept", err, held.held)
	}
}

func TestAKeychainLoginThatCannotNameTheAppKeepsNoPair(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, `{"messaging": `)
	store := slackauth.KeychainStore(emptyKeychain(t), config.SaveLocks{}, path)

	// Act
	err := store.KeepLogin(t.Context(), clientID, pairExpiringIn(0))

	// Assert
	_, loadErr := store.Load(t.Context())
	if !errors.Is(err, slackauth.ErrNotKept) || !errors.Is(loadErr, slackauth.ErrNotLoggedIn) {
		t.Errorf("KeepLogin = %v, then the keychain reads %v; want ErrNotKept and no pair kept without its app",
			err, loadErr)
	}
}

func TestAKeychainLoginTheKeychainRefusesLeavesTheAppNamedBefore(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, `{"messaging": {"kind": "slack", "client_id": "0000.1111"}}`)
	item := refusingKeychain(t)

	// Act
	err := slackauth.KeychainStore(item, config.SaveLocks{}, path).KeepLogin(t.Context(), clientID, pairExpiringIn(0))

	// Assert
	if home := messagingIn(t, path); !errors.Is(err, slackauth.ErrNotKept) || home.ClientID != "0000.1111" {
		t.Errorf("KeepLogin = %v, the home file names %q; want ErrNotKept and the app named before", err, home.ClientID)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// A keychain whose finding its asker cut short is no keychain found and no
// file to fall back to: what was asked fails, saying why, and nothing is
// read from or written to anywhere else.

import (
	"context"
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// unansweredLinux is a Linux with secret-tool whose Secret Service answers
// nothing before its asker gives up.
func unansweredLinux() keychain.Memo {
	return keychain.Remembered(keychain.Platform{
		GOOS: linuxOS,
		Run: func(ctx context.Context, _ proc.Command, _ []byte) ([]byte, error) {
			<-ctx.Done()

			return nil, context.Cause(ctx)
		},
		Exists: func(path string) bool { return path == "/usr/bin/secret-tool" }, CurrentUser: testUser, Getenv: noVariables,
	})
}

// gaveUp is a context its asker has already left.
func gaveUp(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	return ctx
}

func TestAKeeperWhoseKeychainWasCutShortKeepsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	keep := keeping(processEnvironment(), unansweredLinux()).Keeper(gaveUp(t))

	// Act
	err := keepIfAny(gaveUp(t), keep)

	// Assert
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Errorf("keep = %v, want %v: a keeper that keeps nothing, and the file no token", err, keychain.ErrProbeCutShort)
	}
}

// keepIfAny keeps a token through keep, or says there was no keeper to.
func keepIfAny(ctx context.Context, keep func(context.Context, keychain.Service, string) error) error {
	if keep == nil {
		return errNoKeeper
	}

	return keep(ctx, keychain.JiraToken("https://jira.example.com"), "jira-token-1234")
}

// errNoKeeper is a keychain that gave no keeper at all.
var errNoKeeper = errors.New("no keeper")

func TestASlackStoreWhoseKeychainWasCutShortReadsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Config{Messaging: config.Messaging{ClientID: placedClientID}, Path: "/home/example/.workflow.json"}
	store := keeping(placing(t), unansweredLinux()).SlackStore(gaveUp(t), cfg)

	// Act
	_, err := store.Load(t.Context())

	// Assert
	if !errors.Is(err, keychain.ErrProbeCutShort) {
		t.Errorf("load = %v, want %v and no file read in the keychain's place", err, keychain.ErrProbeCutShort)
	}
}

func TestSettingsWhoseKeychainWasCutShortReadsNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	path := writeConfig(t, `{"jira": {"project": "PROJ"}}`)
	deps, _ := keeping(processEnvironment(), unansweredLinux()).Deps(gaveUp(t), config.Config{Path: path},
		onOrigin(t.TempDir(), ""), nil)

	// Act
	read, _, err := deps.Settings.Read()

	// Assert
	if err == nil || read.Jira.Project != "" {
		t.Errorf("Settings.Read = %+v, %v; want nothing read, no store known to show it under", read.Jira, err)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// Forge settings saved while workflow runs — from the web's Settings — reach the
// next forge call, and replace a connection already made with the settings
// before them. The remote is on a host that names no forge, so only the
// settings say which it is, and no call ever leaves for a real one.

import (
	"errors"
	"slices"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
)

const (
	onPremisesHost   = "git.example.com"
	onPremisesRemote = "https://" + onPremisesHost + "/owner/repo.git"
)

// throughCLIOnPremises is the settings that say the remote's host is a GitHub
// reached through gh.
func throughCLIOnPremises() config.Forge {
	return config.Forge{CLI: true, Kind: githubKind, Host: onPremisesHost}
}

func TestForgeSettingsSavedWhileRunningReachTheNextCall(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{})
	where := onOrigin(t.TempDir(), onPremisesRemote)
	deps, controls := processEnvironment().Deps(t.Context(), config.Config{}, where, nil)

	// Act
	kind := controls.UseForgeSettings(throughCLIOnPremises())
	_, _, err := deps.Forge.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if kind != forge.KindGitHub || err != nil {
		t.Errorf("after the save: kind %v, FindPullRequest %v; want GitHub, answered", kind, err)
	}
}

func TestForgeSettingsSavedWhileRunningReplaceTheConnectionMade(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{})
	where := onOrigin(t.TempDir(), onPremisesRemote)
	deps, controls := processEnvironment().Deps(t.Context(), config.Config{Forge: throughCLIOnPremises()}, where, nil)

	_, _, err := deps.Forge.FindPullRequest(t.Context(), "feat/x")
	if err != nil {
		t.Fatalf("the first call = %v, want it answered through gh", err)
	}

	// Act
	controls.UseForgeSettings(config.Forge{})

	_, _, err = deps.Forge.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if !errors.Is(err, forge.ErrUnknownForge) {
		t.Errorf("after the save = %v, want the host no setting names any more (%v)", err, forge.ErrUnknownForge)
	}
}

// A GitLab on a port of this machine nothing listens on, so a request over
// HTTP fails at once, and never leaves it.
const (
	closedHost   = "127.0.0.1:1"
	closedRemote = "https://" + closedHost + "/owner/repo.git"
	closedItem   = "workflow-forge 127.0.0.1"
)

func TestAForgeTokenKeptWhileRunningCarriesTheCallsAfterTheSave(t *testing.T) {
	// Arrange
	// Settings keeps the token in the keychain, so the settings saved with it
	// are the ones in effect before: only the save says the route may change.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	held, system := macOSHolding(map[string]string{})
	process := processEnvironment()
	process.Keychain = system
	settings := config.Forge{Kind: gitlabKind, Host: closedHost}
	deps, controls := process.Deps(t.Context(), config.Config{Forge: settings}, onOrigin(t.TempDir(), closedRemote), nil)

	_, _, err := deps.Forge.FindPullRequest(t.Context(), "feat/x")
	if err != nil {
		t.Fatalf("the first call = %v, want it answered through glab", err)
	}

	ranBefore := glabRuns(glab)

	held.keep(closedItem, "kept-forge-token-7777")
	controls.UseForgeSettings(settings)

	// Act
	_, _, err = deps.Forge.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if err == nil {
		t.Error("the call after the save was answered, want it sent over HTTP to the port nothing listens on")
	}

	if ran := glabRuns(glab); ran != ranBefore {
		t.Errorf("glab ran %d times after the save, want none: the token kept carries the calls", ran-ranBefore)
	}

	if asked := held.services(); occurrences(asked, closedItem) != 2 {
		t.Errorf("the keychain was asked for %q, want the item asked again after the save", asked)
	}
}

// glabRuns is how many times the stand-in glab was asked through its api.
func glabRuns(glab *forgeCLI) int {
	return occurrences(glab.args(), "api")
}

// occurrences is how many of values are value.
func occurrences(values []string, value string) int {
	return len(slices.DeleteFunc(slices.Clone(values), func(each string) bool { return each != value }))
}

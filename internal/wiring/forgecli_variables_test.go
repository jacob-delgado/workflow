// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// gh and glab each read a token from the environment ahead of the login they
// keep, and send it to whatever host a request names. workflow runs them with
// every such variable set empty, which each reads as unset, so what carries
// a request through them is their own login alone: never a token workflow
// ignores, nor one it keeps from the host the request is for.

import (
	"net/http"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
)

// cliTokenVariables are every variable gh or glab reads a token from, or
// signs in from: gh's four, glab's three, and the GitLab one workflow reads
// too, with glab's CI sign-in, which hands it the job's token.
func cliTokenVariables() []string {
	return []string{
		"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN",
		"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN", "GLAB_TOKEN", "GLAB_ENABLE_CI_AUTOLOGIN",
	}
}

// settingEveryTokenVariable sets each of cliTokenVariables in the process.
func settingEveryTokenVariable(t *testing.T) {
	t.Helper()

	for _, name := range cliTokenVariables() {
		t.Setenv(name, "variable-token-of-"+name)
	}
}

// requireRunWithoutTokens fails t where the fake's last run saw any of
// cliTokenVariables with a value.
func requireRunWithoutTokens(t *testing.T, program *forgeCLI) {
	t.Helper()

	for _, name := range cliTokenVariables() {
		if value, _ := program.variable(name); value != "" {
			t.Errorf("the forge's CLI ran with %s=%q, want it empty", name, value)
		}
	}
}

func TestTheForgeCLIRunsWithEveryTokenVariableEmpty(t *testing.T) {
	cases := map[string]struct {
		install func(t *testing.T) *forgeCLI
		remote  string
	}{
		"GitHub": {
			install: func(t *testing.T) *forgeCLI {
				t.Helper()

				return installForgeCLI(t, "gh", forgeReplies{})
			},
			remote: remoteGitHub,
		},
		"GitLab": {
			install: func(t *testing.T) *forgeCLI {
				t.Helper()

				return installForgeCLI(t, "glab", forgeReplies{})
			},
			remote: remoteGitLab,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			stub := tt.install(t)
			settingEveryTokenVariable(t)

			seams := wired(t, config.Config{Forge: config.Forge{CLI: true}}, onOrigin(t.TempDir(), tt.remote), nil)

			// Act
			_, _, err := seams.Forge.FindPullRequest(t.Context(), "feat/x")
			// Assert
			if err != nil {
				t.Fatalf("FindPullRequest through the forge's CLI: %v", err)
			}

			requireRunWithoutTokens(t, stub)
		})
	}
}

func TestAskingGhForATokenRunsItWithEveryTokenVariableEmpty(t *testing.T) {
	// Arrange
	// $GH_HOST names another host, so the enterprise token is not this one's,
	// and gh, asked, would otherwise hand it over all the same.
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	settingEveryTokenVariable(t)
	t.Setenv("GH_HOST", "other.example.com")

	resolver := processEnvironment().ForgeResolver(config.Forge{})

	// Act
	token, source, err := resolver.Resolve(t.Context(), forge.KindGitHub, onPremisesHost)

	// Assert
	if err != nil || source != forge.SourceCLI || token.Secret() != "stand-in-token" {
		t.Fatalf("Resolve = %v from %v, %v; want gh's own token", token, source, err)
	}

	requireRunWithoutTokens(t, ghStub)
}

func TestTheForgeCLIUnderTheKeychainWithNoItemRunsWithEveryTokenVariableEmpty(t *testing.T) {
	// Arrange
	// Where a keychain keeps credentials the variables are ignored, so gh,
	// carrying the request for want of an item, must not carry one of them.
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	settingEveryTokenVariable(t)

	_, system := macOSHolding(map[string]string{})
	process := processEnvironment()
	process.Keychain = system

	access, err := process.ReachForge(t.Context(), config.Forge{}, githubOwnerRepo(), githubAPI, overHTTP())
	if err != nil || access.Through != "gh" {
		t.Fatalf("ReachForge = %v through %q, want gh carrying the requests", err, access.Through)
	}

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, branchPulls, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	response, err := access.Doer(request)
	// Assert
	if err != nil {
		t.Fatalf("the request through gh: %v", err)
	}

	_ = response.Body.Close()

	requireRunWithoutTokens(t, ghStub)
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// gh and glab come to carry a forge's requests four ways: forge.cli on, or
// no token found, each where a keychain keeps credentials and where none
// does. On each, the program runs with no token variable it would send, and
// is sent to the repository's own host: gh by its full URL, glab by
// --hostname, never the host its working directory's remote names.

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// The hosts of a GitHub Enterprise Server and a self-managed GitLab, which
// no token variable names: $GH_HOST names another, and $GITLAB_HOST none.
const (
	enterpriseHost = "ghes.example.com"
	selfManaged    = "gitlab.example.com"
)

// glabProgram is GitLab's CLI.
const glabProgram = "glab"

// cliRoute is a forge one of the CLIs carries requests to, and a read of it.
type cliRoute struct {
	program string
	repo    forge.Repo
	base    string
	read    string
}

// cliRoutes are a GitHub Enterprise Server's route, through gh, and a
// self-managed GitLab's, through glab.
func cliRoutes() map[string]cliRoute {
	githubBase := "https://" + enterpriseHost + "/api/v3"
	gitlabBase := "https://" + selfManaged + "/api/v4"

	return map[string]cliRoute{
		"gh": {
			program: "gh",
			repo:    forge.Repo{Kind: forge.KindGitHub, Host: enterpriseHost, Path: ownerRepo},
			base:    githubBase, read: githubBase + "/repos/owner/repo/pulls?head=x",
		},
		glabProgram: {
			program: glabProgram,
			repo:    forge.Repo{Kind: forge.KindGitLab, Host: selfManaged, Path: ownerRepo},
			base:    gitlabBase, read: gitlabBase + "/projects/owner%2Frepo/merge_requests?source_branch=x",
		},
	}
}

// cliWay is how the CLI came to carry the requests: forge.cli, and whether a
// keychain, holding no item, keeps credentials.
type cliWay struct {
	cli      bool
	keychain bool
}

// cliWays are the four.
func cliWays() map[string]cliWay {
	return map[string]cliWay{
		"forge.cli, no keychain":         {cli: true},
		"forge.cli, keychain":            {cli: true, keychain: true},
		"no token found, no keychain":    {},
		"no token found, keychain empty": {keychain: true},
	}
}

// sentHost is the host the stand-in was sent to: the host of gh's URL, or
// the name glab was handed with --hostname.
func sentHost(t *testing.T, program string, args []string) string {
	t.Helper()

	if program == glabProgram {
		at := slices.Index(args, "--hostname")
		if at < 0 || at+1 >= len(args) {
			t.Fatalf("glab was called as %v, with no --hostname", args)
		}

		return args[at+1]
	}

	address, err := url.Parse(args[len(args)-1])
	if err != nil {
		t.Fatalf("gh was handed %q, no URL: %v", args[len(args)-1], err)
	}

	return address.Host
}

func TestEveryWayTheForgeCLICarriesARequestKeepsItsTokensToItsHost(t *testing.T) {
	for routeName, route := range cliRoutes() {
		for wayName, way := range cliWays() {
			t.Run(routeName+", "+wayName, func(t *testing.T) {
				// Arrange
				stub := installForgeCLI(t, route.program, forgeReplies{asGh: true})
				settingEveryTokenVariable(t)
				t.Setenv("GH_HOST", "other.example.com")
				t.Setenv("GITLAB_HOST", "")
				t.Setenv("GL_HOST", "")

				process := processEnvironment()
				if way.keychain {
					_, process.Keychain = macOSHolding(map[string]string{})
				}

				settings := config.Forge{CLI: way.cli}

				access, err := process.ReachForge(t.Context(), settings, route.repo, route.base, overHTTP())
				if err != nil || access.Through != route.program {
					t.Fatalf("ReachForge = %v through %q, want %s carrying the requests", err, access.Through, route.program)
				}

				request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, route.read, nil)
				if err != nil {
					t.Fatal(err)
				}

				// Act
				response, err := access.Doer(request)
				// Assert
				if err != nil {
					t.Fatalf("the request through %s: %v", route.program, err)
				}

				_ = response.Body.Close()

				requireRunWithoutTokens(t, stub)

				if host := sentHost(t, route.program, stub.args()); host != route.repo.Host {
					t.Errorf("%s was sent to %q, want the repository's host %q", route.program, host, route.repo.Host)
				}
			})
		}
	}
}

func TestGhHandsOverNoEnterpriseTokenForAHostGHHostDoesNotName(t *testing.T) {
	// Arrange
	// gh hands the enterprise token over for whatever host it is asked about,
	// and $GH_HOST names the one it is for: a repository naming another host
	// must not be given it.
	const scoped = "enterprise-token-for-ghes"

	installForgeCLI(t, "gh", forgeReplies{asGh: true})
	t.Setenv("GH_HOST", enterpriseHost)
	t.Setenv("GH_ENTERPRISE_TOKEN", scoped)
	t.Setenv("GITHUB_ENTERPRISE_TOKEN", scoped)

	resolver := processEnvironment().ForgeResolver(config.Forge{})

	// Act
	token, source, err := resolver.Resolve(t.Context(), forge.KindGitHub, "forge.attacker.example")

	// Assert
	if token.Secret() == scoped || !errors.Is(err, forge.ErrNoToken) {
		t.Errorf("Resolve = %v from %v, %v; want no token, %v", token, source, err, forge.ErrNoToken)
	}
}

// A keychain is consulted for its item alone: gh is never asked for a token
// there, so it never runs with the variables at all.
func TestUnderAKeychainGhIsNeverAskedForAToken(t *testing.T) {
	// Arrange
	stub := installForgeCLI(t, "gh", forgeReplies{asGh: true})
	settingEveryTokenVariable(t)

	held, system := macOSHolding(map[string]string{})
	process := processEnvironment()
	process.Keychain = system

	repo := cliRoutes()["gh"].repo

	// Act
	_, err := process.ReachForge(t.Context(), config.Forge{}, repo, cliRoutes()["gh"].base, overHTTP())

	// Assert
	if err != nil || stub.tokenLookups() != 0 {
		t.Errorf("ReachForge = %v after %d asks of gh for a token, want none", err, stub.tokenLookups())
	}

	if asked := held.services(); !slices.Equal(asked, []string{string(keychain.ForgeToken(enterpriseHost))}) {
		t.Errorf("the keychain was asked for %v, want the item for %s alone", asked, enterpriseHost)
	}
}

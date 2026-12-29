// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// ReachForge is how doctor --online and every forge seam reach the forge: over
// HTTP with the token it found, or through gh or glab, which sign each request
// themselves and are handed its body on standard input.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// githubAPI and gitlabAPI are the API bases of github.com and gitlab.com,
// which no test here ever reaches.
const (
	githubAPI = "https://api.github.com"
	gitlabAPI = "https://gitlab.com/api/v4"
)

// branchPulls is a read of a branch's pull requests, which the stand-in gh
// answers.
const branchPulls = githubAPI + "/repos/owner/repo/pulls?head=x"

// errBodyGone is a request body that fails as it is read.
var errBodyGone = errors.New("the body went away")

// overHTTP is how these tests' requests travel when no CLI carries them: over
// the default client, unbounded.
func overHTTP() wiring.Requests {
	return wiring.Requests{HTTP: http.DefaultClient.Do}
}

// ownerRepo is the path of the repository remoteGitHub and remoteGitLab
// name.
const ownerRepo = "owner/repo"

// githubOwnerRepo is the repository remoteGitHub names, as the forge reads it.
func githubOwnerRepo() forge.Repo {
	return forge.Repo{Kind: forge.KindGitHub, Host: hostGitHub, Path: ownerRepo}
}

// gitlabOwnerRepo is the repository remoteGitLab names, as the forge reads it.
func gitlabOwnerRepo() forge.Repo {
	return forge.Repo{Kind: forge.KindGitLab, Host: "gitlab.com", Path: ownerRepo}
}

func TestReachingAForgeOverHTTPCarriesTheTokenItFound(t *testing.T) {
	// Arrange
	// GitHub's own variable holds the token, and there is no gh to ask.
	const token = "forge-token-for-tests"

	t.Setenv("GITHUB_TOKEN", token)
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir())

	// Act
	process := processEnvironment()

	access, err := process.ReachForge(t.Context(), config.Forge{}, githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if err != nil || access.Token.Secret() != token {
		t.Fatalf("ReachForge = %v, carrying %v; want the token from the environment", err, access.Token)
	}

	if access.Via != "token from the environment" {
		t.Errorf("ReachForge says it reached the forge %q, want by the token from the environment", access.Via)
	}
}

func TestReachingAForgeWithNoTokenGoesThroughItsCLI(t *testing.T) {
	// Arrange
	// glab gives no token, and none is set: glab's own login is the one there
	// is.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	t.Setenv("GITLAB_HOST", "")
	t.Setenv("GL_HOST", "")

	process := processEnvironment()

	// Act
	access, err := process.ReachForge(t.Context(), config.Forge{}, gitlabOwnerRepo(), gitlabAPI, overHTTP())

	// Assert
	if err != nil || access.Through != glabProgram || access.Via != "through glab's own login" {
		t.Errorf("ReachForge = %+v, %v; want the forge reached through glab's own login", access, err)
	}

	if args := glab.args(); len(args) != 0 {
		t.Errorf("glab was run as %v before any request was made", args)
	}
}

func TestReachingAForgeOfNoKnownKindGoesThroughNoCLI(t *testing.T) {
	// Arrange
	// gh and glab are both installed, and forge.cli is on, but neither speaks
	// for a forge workflow cannot name.
	installForgeCLI(t, "gh", forgeReplies{})
	installForgeCLI(t, "glab", forgeReplies{})

	process := processEnvironment()
	repo := forge.Repo{Kind: forge.KindUnknown, Host: "git.example.com", Path: ownerRepo}

	// Act
	access, err := process.ReachForge(t.Context(), config.Forge{CLI: true}, repo, githubAPI, overHTTP())

	// Assert
	if !errors.Is(err, forge.ErrNoToken) || access.Through != "" {
		t.Errorf("ReachForge = %+v, %v; want no token and no CLI", access, err)
	}
}

func TestTheForgeCLIRunsNothingForARequestBodyItCannotRead(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	cfg, _ := githubCLIWorkspace(t)

	process := processEnvironment()

	access, err := process.ReachForge(t.Context(), cfg.Forge, githubOwnerRepo(), githubAPI, overHTTP())
	if err != nil {
		t.Fatalf("ReachForge through gh: %v", err)
	}

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		githubAPI+"/repos/owner/repo/pulls", iotest.ErrReader(errBodyGone))
	if err != nil {
		t.Fatal(err)
	}

	// Act
	//nolint:bodyclose // no request leaves, so there is no answer to close; the Assert requires it nil.
	response, err := access.Doer(request)

	// Assert
	if response != nil || !errors.Is(err, errBodyGone) || !strings.Contains(err.Error(), "reading the request body") {
		t.Errorf("Doer = %v, %v; want no answer and the body's own failure", response, err)
	}

	if args := ghStub.args(); len(args) != 0 {
		t.Errorf("gh was run as %v for a request whose body could not be read", args)
	}
}

func TestReachingAForgeThroughItsCLIAsksForNoToken(t *testing.T) {
	// Arrange
	// No token in the environment, so finding one would ask gh for it: the CLI
	// signs every request itself, and that ask would be for nothing.
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	t.Setenv("GITHUB_TOKEN", "")

	cfg, _ := githubCLIWorkspace(t)

	// Act
	process := processEnvironment()

	access, err := process.ReachForge(t.Context(), cfg.Forge, githubOwnerRepo(), githubAPI, overHTTP())

	// Assert
	if err != nil || access.Through != "gh" || access.Via != "through gh's own login" {
		t.Fatalf("ReachForge = %+v, %v; want the forge reached through gh's own login", access, err)
	}

	if lookups := ghStub.tokenLookups(); lookups != 0 {
		t.Errorf("gh auth token ran %d times, want none: the CLI carries its own login", lookups)
	}
}

func TestAForgeCLIRequestOutlivesTheContextItsConnectionWasMadeUnder(t *testing.T) {
	// Arrange
	// A connection is kept and used again, so the context it was made under
	// may have ended by the time a later request goes through it.
	installForgeCLI(t, "gh", forgeReplies{})
	cfg, _ := githubCLIWorkspace(t)

	connecting, connected := context.WithCancel(t.Context())
	process := processEnvironment()

	access, err := process.ReachForge(connecting, cfg.Forge, githubOwnerRepo(), githubAPI, overHTTP())
	if err != nil {
		t.Fatalf("ReachForge through gh: %v", err)
	}

	connected()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, branchPulls, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	response, err := access.Doer(request)
	// Assert
	if err != nil {
		t.Fatalf("Doer = %v; want the request answered under its own context", err)
	}

	_ = response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Errorf("Doer answered %d, want gh's 200", response.StatusCode)
	}
}

func TestAForgeCLIGoneFromPATHAfterTheForgeWasReachedFailsItsRequest(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{})
	cfg, _ := githubCLIWorkspace(t)

	process := processEnvironment()

	access, err := process.ReachForge(t.Context(), cfg.Forge, githubOwnerRepo(), githubAPI, overHTTP())
	if err != nil {
		t.Fatalf("ReachForge through gh: %v", err)
	}

	t.Setenv("PATH", t.TempDir())

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, branchPulls, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	//nolint:bodyclose // no program runs, so there is no answer to close; the Assert requires it nil.
	response, err := access.Doer(request)

	// Assert
	if response != nil || !errors.Is(err, proc.ErrNotFound) {
		t.Errorf("Doer = %v, %v; want no answer and %v", response, err, proc.ErrNotFound)
	}
}

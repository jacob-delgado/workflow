// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// The CLI transport translates a forge request into a gh/glab `api` invocation
// and parses the reply. These drive it through Environment.Deps against a
// stand-in gh or glab that records what it was asked to do, so both the
// invocation and the transport's failure handling are observed without a real
// forge tool.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
)

func TestTheForgeCLIReadsThroughGHWithTheFullURL(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	cfg, where := githubCLIWorkspace(t)

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, found, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if err != nil || found {
		t.Fatalf("FindPullRequest = %v, %v; want the fake's empty answer and no error", found, err)
	}

	args := ghStub.args()
	if len(args) == 0 || args[0] != "api" {
		t.Fatalf("gh was called as %v, want an `api` invocation", args)
	}

	if last := args[len(args)-1]; !strings.HasPrefix(last, "https://api.github.com/repos/owner/repo/pulls?") {
		t.Errorf("gh read %q, want the full GitHub URL passed through unchanged", last)
	}
}

func TestTheForgeCLISendsAWriteBodyOnStandardInput(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	cfg, where := githubCLIWorkspace(t)

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, err := seams.CreatePullRequest(t.Context(), forge.NewPullRequest{Title: "fix: token"})
	// Assert
	if err != nil {
		t.Fatalf("CreatePullRequest: %v", err)
	}

	if args := ghStub.args(); !containsAll(args, "-X", http.MethodPost, "--input", "-") {
		t.Errorf("gh was called as %v, want a POST reading its body from standard input", args)
	}

	if body := ghStub.stdin(); !strings.Contains(body, `"fix: token"`) {
		t.Errorf("gh received %q on standard input, want the pull request payload", body)
	}
}

func TestTheForgeCLITrimsTheBaseForGitLab(t *testing.T) {
	// Arrange
	glab := installForgeCLI(t, "glab", forgeReplies{})
	cfg := config.Config{Forge: config.Forge{CLI: true}}
	where := onOrigin(t.TempDir(), remoteGitLab)

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")
	// Assert
	if err != nil {
		t.Fatalf("FindPullRequest through glab: %v", err)
	}

	args := glab.args()
	if len(args) == 0 {
		t.Fatalf("glab was never called")
	}

	last := args[len(args)-1]

	underRoot := strings.HasPrefix(last, "projects/") && strings.Contains(last, "merge_requests")
	if strings.HasPrefix(last, "https://") || !underRoot {
		t.Errorf("glab endpoint = %q, want the path under its API root with the base trimmed off", last)
	}
}

func TestTheForgeCLINamesTheHostOfTheRepositoryToGlab(t *testing.T) {
	// Arrange
	// glab otherwise asks the host its working directory's remote names, which
	// need not be the repository's: the web serves several, from one directory.
	// glab refuses a port in --hostname; the port is its login's api_host.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	cfg := config.Config{Forge: config.Forge{CLI: true, Kind: gitlabKind, Host: "gitlab.example.com:8443"}}
	where := onOrigin(t.TempDir(), "https://gitlab.example.com:8443/owner/repo.git")

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	args := glab.args()
	if err != nil || !slices.Contains(args, "--hostname") ||
		args[slices.Index(args, "--hostname")+1] != "gitlab.example.com" {
		t.Errorf("FindPullRequest = %v, glab called as %v; want --hostname naming the repository's host alone",
			err, args)
	}
}

func TestTheForgeCLIReportsAnUnreadableReply(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{garbage: true})
	cfg, where := githubCLIWorkspace(t)

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "unreadable response") {
		t.Errorf("FindPullRequest = %v, want an unreadable-response error from the CLI transport", err)
	}
}

func TestTheForgeCLINeverQuotesAReplyItCannotRead(t *testing.T) {
	// Arrange
	// What a program printed that is no HTTP answer could be anything, a
	// credential among it, and the failure reaches the screen.
	const printed = "printed-forge-token-4444"

	dir := t.TempDir()
	write(t, filepath.Join(dir, "gh"), "#!/bin/sh\necho "+printed+"\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg, where := githubCLIWorkspace(t)
	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if err == nil || strings.Contains(err.Error(), printed) {
		t.Errorf("FindPullRequest = %v, want a failure that quotes nothing gh printed", err)
	}
}

func TestTheForgeCLIReportsACommandFailure(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{fail: true})
	cfg, where := githubCLIWorkspace(t)

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	// The run's own failure is reported, not the parse of the garbage it left.
	saidWhyItFailed := err != nil && strings.Contains(err.Error(), "boom on stderr")
	if !saidWhyItFailed || strings.Contains(err.Error(), "unreadable response") {
		t.Errorf("FindPullRequest = %v, want the CLI command's own failure surfaced", err)
	}
}

func TestTheForgeFallsBackToHTTPWhenTheCLIToolIsMissing(t *testing.T) {
	// Arrange
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir()) // no gh here

	cfg := config.Config{Forge: config.Forge{CLI: true, Kind: githubKind, Host: hostGitHub}}
	where := onOrigin(t.TempDir(), remoteGitHub)

	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	// The CLI was asked for but is not installed, so HTTP is used — and HTTP
	// needs a token the CLI would have carried itself.
	if !errors.Is(err, forge.ErrNoToken) {
		t.Errorf("FindPullRequest = %v, want %v", err, forge.ErrNoToken)
	}
}

func TestTheForgeCLIKeepsARefusalsReasonWhole(t *testing.T) {
	// Arrange
	// gh holds no token it will hand over, so the forge client carries a
	// stand-in for one; the forge's reason must come through as it wrote it.
	dir := t.TempDir()
	write(t, filepath.Join(dir, "gh"), "#!/bin/sh\n"+
		"if [ \"$1\" = auth ]; then exit 1; fi\n"+
		"printf 'HTTP/1.1 403 Forbidden\\r\\nContent-Type: application/json\\r\\n\\r\\n'\n"+
		"printf '{\"message\":\"the client cannot do this\"}'\n", 0o755)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg, where := githubCLIWorkspace(t)
	seams := wired(t, cfg, where, nil).Forge

	// Act
	_, _, err := seams.FindPullRequest(t.Context(), "feat/x")

	// Assert
	if !errors.Is(err, forge.ErrRefused) || !strings.Contains(err.Error(), "the client cannot do this") {
		t.Errorf("FindPullRequest = %v, want the forge's refusal with its reason whole", err)
	}
}

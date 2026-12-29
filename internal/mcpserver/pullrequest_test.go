// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// pullURL is where the pull request the forge opens lives.
const pullURL = "https://github.com/owner/repo/pull/42"

// opened is pull_request_open's answer.
type opened struct {
	Done   bool   `json:"done"`
	Said   string `json:"said"`
	Opened *struct {
		Pull      api.PullRequest `json:"pull"`
		FollowUps []struct {
			Action string `json:"action"`
			Done   bool   `json:"done"`
		} `json:"follow_ups"`
	} `json:"opened"`
}

// pushed is a push that went through.
func pushed() proc.Output {
	lines := make(chan string)
	close(lines)

	return proc.Output{Lines: lines, Wait: func() error { return nil }, Stop: func() {}}
}

// openingDeps are deps granting notify over a feature branch with one
// unpushed commit and no pull request yet, a forge that opens #42, and a
// tracker that offers PROJ-7 the move to In Review, the review status,
// recording every write into made. Messaging would announce a pull request
// as it opens.
func openingDeps(made *writes) mcpserver.Deps {
	cfg := config.Default()
	cfg.Jira.ReviewStatus = "In Review"
	cfg.Messaging.AutoAnnounce = true

	tracker := trackerSeams()
	tracker.Transitions = func(context.Context, jira.Key) ([]jira.Transition, error) {
		return []jira.Transition{{ID: "41", Name: "Review", ToStatus: "In Review"}}, nil
	}
	tracker.Transition = func(_ context.Context, key jira.Key, to jira.Transition, _ []jira.FieldValue) error {
		made.record("move " + string(key) + " to " + to.ToStatus)

		return nil
	}
	tracker.LinkPullRequest = func(_ context.Context, key jira.Key, url, _ string) error {
		made.record("link " + url + " on " + string(key))

		return nil
	}

	return mcpserver.Deps{
		Jira: tracker, Git: openingGit(made), Forge: openingForge(made), Config: cfg, Grant: tier.Notify,
		Version: testName, Projects: []string{project},
	}
}

// openingGit is a feature branch for PROJ-7, one commit ahead of a base it
// was never pushed beside, recording each push into made.
func openingGit(made *writes) seams.Git {
	return seams.Git{
		Branch: func(context.Context) (gitrepo.Branch, error) {
			return gitrepo.Branch{
				Name: startedBranch, Head: "b2", Base: originMain, BaseRemote: originRemote,
				PushRemote: originRemote, Commits: []gitrepo.Commit{{Hash: "b2", Subject: "feat: redact tokens"}},
			}, nil
		},
		Push: func(_ context.Context, branch string) (proc.Output, error) {
			made.record("push " + branch)

			return pushed(), nil
		},
	}
}

// openingForge has no pull request for the branch until it opens #42,
// recording the open into made.
func openingForge(made *writes) seams.Forge {
	return seams.Forge{
		Kind: forge.KindGitHub,
		FindPullRequest: func(context.Context, string) (forge.PullRequest, bool, error) {
			return forge.PullRequest{}, false, nil
		},
		CreatePullRequest: func(_ context.Context, request forge.NewPullRequest) (forge.Created, error) {
			made.record("open " + request.Title + " into " + request.Base)

			return forge.Created{Pull: forge.PullRequest{Number: 42, URL: pullURL, Title: request.Title}}, nil
		},
	}
}

func TestPullRequestOpenFollowsUpAsPRYesDoes(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	session := serve(t, openingDeps(made))

	// Act
	result := call(t, session, "pull_request_open", map[string]any{})

	// Assert
	answer := structured[opened](t, result)
	want := []string{
		"push feat/PROJ-7-redact-tokens", "open feat: redact tokens into main",
		"link " + pullURL + " on PROJ-7", "move PROJ-7 to In Review",
	}

	if !answer.Done || answer.Opened == nil || answer.Opened.Pull.Number != 42 || !slices.Equal(made.made, want) {
		t.Errorf("pull_request_open = %+v (failure %q), made %v; want %v", answer, failure(result), made.made, want)
	}
}

func TestPullRequestOpenArmsNoAnnouncementWithAutoAnnounceOn(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, openingDeps(&writes{}))

	// Act
	result := call(t, session, "pull_request_open", map[string]any{})

	// Assert
	answer := structured[map[string]any](t, result)

	encoded, err := json.Marshal(answer)
	if err != nil || answer["opened"] == nil || strings.Contains(string(encoded), "announce") {
		t.Errorf("pull_request_open = %s (failure %q), want it opened with nothing armed", encoded, failure(result))
	}
}

func TestPullRequestOpenUnderDryRunOpensNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &writes{}
	deps := openingDeps(made)
	deps.DryRun = true
	session := serve(t, deps)

	// Act
	result := call(t, session, "pull_request_open", map[string]any{})

	// Assert
	answer := structured[opened](t, result)
	if answer.Done || !strings.Contains(answer.Said, "open feat: redact tokens") || len(made.made) != 0 {
		t.Errorf("pull_request_open under --dry-run = %+v, made %v; want it said alone", answer, made.made)
	}
}

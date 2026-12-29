// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/jacob-delgado/workflow/internal/forge"
)

// shownHead is the commit a merge was shown the pull request at.
const shownHead = "4f1c2e9a7b3d5c6e8f0a1b2c3d4e5f6a7b8c9d0e"

func TestMergeSendsTheHeadItWasGiven(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		repo forge.Repo
		path string
	}{
		github: {repo: githubRepo(), path: githubPullsPath + "/7/merge"},
		gitlab: {repo: gitlabRepo(), path: gitlabMergesPath + "/7/merge"},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			client, seen := recordingForge(t, answering(http.StatusOK, `{"merged":true}`))

			// Act
			err := client.Merge(t.Context(), each.repo, forge.PullRequest{Number: 7, HeadCommit: shownHead},
				forge.MergeSquash)

			// Assert
			asked := lastRequest(t, seen)
			if err != nil || asked.method != http.MethodPut || asked.path != each.path {
				t.Fatalf("Merge = %v, asked %s %s; want PUT %s", err, asked.method, asked.path, each.path)
			}

			if asked.body["sha"] != shownHead {
				t.Errorf("sent sha = %v, want the head the merge was given, %s", asked.body["sha"], shownHead)
			}
		})
	}
}

func TestAMergeOfAHeadThatMovedIsRefusedAsMoved(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		repo forge.Repo
		body string
	}{
		github: {repo: githubRepo(), body: `{"message":"Head branch was modified. Review and try the merge again."}`},
		gitlab: {repo: gitlabRepo(), body: `{"message":"SHA does not match HEAD of source branch"}`},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			client, _ := recordingForge(t, answering(http.StatusConflict, each.body))

			// Act
			err := client.Merge(t.Context(), each.repo, forge.PullRequest{Number: 7, HeadCommit: shownHead},
				forge.MergeCommit)

			// Assert
			if !errors.Is(err, forge.ErrHeadMoved) {
				t.Errorf("Merge = %v, want forge.ErrHeadMoved", err)
			}
		})
	}
}

func TestAMergeWithNoHeadSendsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	client, seen := recordingForge(t, answering(http.StatusOK, `{"merged":true}`))

	// Act
	err := client.Merge(t.Context(), githubRepo(), forge.PullRequest{Number: 7}, forge.MergeCommit)

	// Assert
	asked := lastRequest(t, seen)
	if _, sent := asked.body["sha"]; err != nil || sent {
		t.Errorf("Merge = %v, sent %v; want no sha for a pull request read with no head", err, asked.body)
	}
}

func TestAConflictOnAMergeWithNoHeadIsNotAMovedHead(t *testing.T) {
	t.Parallel()

	// Arrange
	client, _ := recordingForge(t, answering(http.StatusConflict, `{"message":"Merge conflict"}`))

	// Act
	err := client.Merge(t.Context(), gitlabRepo(), forge.PullRequest{Number: 7}, forge.MergeCommit)

	// Assert
	if err == nil || errors.Is(err, forge.ErrHeadMoved) {
		t.Errorf("Merge = %v, want a failure other than forge.ErrHeadMoved", err)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// A forge issue keeps its links on its own page, so where Jira and the
// forge's issues are one tracker, a forge number's linked pages are none,
// read from neither.
func TestLinkedPagesOfAForgeIssueAreNoneWithoutAskingJira(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	stand := &fakeJira{}
	tracker := bothTrackers(t, stand)

	// Act
	pages, err := tracker.LinkedPages(t.Context(), "42")

	// Assert
	if err != nil || pages == nil || len(pages) != 0 || len(stand.requests()) != 0 || len(ghStub.args()) != 0 {
		t.Errorf("LinkedPages(42) = %v, %v; Jira asked %v, gh asked %v; want none, asking neither",
			pages, err, stand.requests(), ghStub.args())
	}
}

func TestLinkedPagesOfAForgeTrackersIssueAreNone(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{})
	tracker := forgeTracker(t)

	// Act
	pages, err := tracker.LinkedPages(t.Context(), "42")

	// Assert
	if err != nil || pages == nil || len(pages) != 0 || len(ghStub.args()) != 0 {
		t.Errorf("LinkedPages(42) = %v, %v; gh asked %v; want none, asking nothing", pages, err, ghStub.args())
	}
}

func TestLinkedPagesOfAJiraIssueAreItsRemoteLinks(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{})

	stand := &fakeJira{}
	tracker := bothTrackers(t, stand)

	// Act
	_, err := tracker.LinkedPages(t.Context(), jiraKey)

	// Assert
	if !slices.ContainsFunc(stand.requests(), func(asked string) bool {
		return strings.HasPrefix(asked, "GET ") && strings.Contains(asked, "/issue/PROJ-1/remotelink")
	}) {
		t.Errorf("LinkedPages(PROJ-1) = %v, Jira asked %v; want its remote links read", err, stand.requests())
	}
}

func TestJiraAloneReadsNoLinkedPagesOfAForgeNumber(t *testing.T) {
	t.Parallel()

	// Arrange
	stand := &fakeJira{}
	cfg := config.Default()
	cfg.Jira = config.Jira{BaseURL: stand.serve(t), Token: jiraToken}
	tracker := wired(t, cfg, wiring.Workspace{Root: t.TempDir()}, nil).Jira

	// Act
	_, err := tracker.LinkedPages(t.Context(), "42")

	// Assert
	if !errors.Is(err, jira.ErrNotFound) || len(stand.requests()) != 0 {
		t.Errorf("LinkedPages(42) = %v, Jira asked %v; want jira.ErrNotFound before Jira is asked", err, stand.requests())
	}
}

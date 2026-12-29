// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package messaging_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/messaging"
)

func TestATeamsAnnouncementShowsHTMLInAValueAsText(t *testing.T) {
	t.Parallel()

	// Arrange
	announcement := messaging.Announcement{
		Kind:             config.KindTeams,
		Author:           "a&b",
		PullRequestURL:   "https://forge.example/pull/1",
		PullRequestTitle: `Fix <img src="https://x.example/t.png"> <a href="https://x.example/sso">Approve</a>`,
		IssueKey:         "PROJ-1",
		IssueSummary:     "<b>urgent</b>",
		IssueURL:         "https://jira.example/browse/PROJ-1",
	}

	// Act
	got := announcement.Text()

	// Assert
	if strings.Contains(got, "<") {
		t.Errorf("Text() = %q, want no < from a value, which Teams would read as opening HTML", got)
	}

	for _, want := range []string{"&lt;img", "&lt;a href=", "&lt;/a", "&lt;b", "a&amp;b"} {
		if !strings.Contains(got, want) {
			t.Errorf("Text() = %q, want %q", got, want)
		}
	}
}

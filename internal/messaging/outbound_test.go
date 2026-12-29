// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package messaging_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/messaging"
)

// pullURL is the pull request, and issueKey the issue, each announcement here
// is for.
const (
	pullURL  = "https://forge.example/pull/1"
	issueKey = "PROJ-1"
)

func TestATeamsAnnouncementShowsHTMLInAValueAsText(t *testing.T) {
	t.Parallel()

	// Arrange
	announcement := messaging.Announcement{
		Kind:             config.KindTeams,
		Author:           "a&b",
		PullRequestURL:   pullURL,
		PullRequestTitle: `Fix <img src="https://x.example/t.png"> <a href="https://x.example/sso">Approve</a>`,
		IssueKey:         issueKey,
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

func TestAPlainWebhookAnnouncementPingsNoChannel(t *testing.T) {
	t.Parallel()

	values := map[string]string{
		"@channel":                            "@channel prod is down",
		"@here":                               "see this @here",
		"@all":                                "(@all) look",
		"@everyone in capitals":               "@EVERYONE look",
		"Slack's channel mention":             "<!channel> look",
		"Slack's mention of a person":         "<@U123> look",
		"after an underscore":                 "fix _@channel now",
		"after underscores":                   "__@all look",
		"in italics":                          "fix _@here_ now",
		"after a full stop and an underscore": "see a._@channel",
	}

	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			announcement := messaging.Announcement{
				Kind:             config.KindWebhook,
				Author:           value,
				PullRequestURL:   pullURL,
				PullRequestTitle: value,
				IssueKey:         issueKey,
				IssueSummary:     value,
			}

			// Act
			got := strings.ToLower(announcement.Text())

			// Assert
			for _, mention := range []string{"@channel", "@here", "@all", "@everyone", "<!", "<@"} {
				if strings.Contains(got, mention) {
					t.Errorf("Text() = %q, want %q broken so the service reads no mention", got, mention)
				}
			}
		})
	}
}

func TestAPlainWebhookAnnouncementKeepsAnAtInsideAWordAsWritten(t *testing.T) {
	t.Parallel()

	// An @ inside a word mentions no one, whatever the word before it ends in.
	titles := map[string]string{
		"after a letter":           "Mail ana@all.example about it",
		"after a digit":            "Mail 42@here.example about it",
		"after an underscore":      "Mail ana_@channel.example about it",
		"after a non-ASCII letter": "Mail zoë@all.example about it",
	}

	for name, title := range titles {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			announcement := messaging.Announcement{
				Kind: config.KindWebhook, PullRequestURL: pullURL, PullRequestTitle: title,
			}

			// Act
			got := announcement.Text()

			// Assert
			if !strings.Contains(got, title) {
				t.Errorf("Text() = %q, want %q kept as written", got, title)
			}
		})
	}
}

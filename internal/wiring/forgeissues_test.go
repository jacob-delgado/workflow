// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// When there is no Jira, the forge's own issues back the Issues pane. These
// drive that tracker through Environment.Deps — its Search, Issue, Transitions
// and Transition seams — against a stand-in gh answering the issue endpoints.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// theBugList is the assigned-issue search the fake forge answers with, and
// theBugDetail is that same issue read in full.
const (
	theBugList   = `{"items":[{"number":42,"html_url":"https://github.com/owner/repo/issues/42","title":"the bug"}]}`
	theBugDetail = `{"number":42,"html_url":"https://github.com/owner/repo/issues/42",` +
		`"title":"the bug","body":"it broke","user":{"login":"ana"}}`
)

// forgeTracker is the Issues-pane tracker backed by the forge — no Jira
// configured — pointed at github.com through its CLI.
func forgeTracker(t *testing.T) seams.Jira {
	t.Helper()

	cfg := config.Config{Forge: config.Forge{CLI: true, Kind: githubKind, Host: hostGitHub}}
	where := onOrigin(t.TempDir(), remoteGitHub)

	return wired(t, cfg, where, nil).Jira
}

func TestTheForgeTrackerListsAssignedIssuesAsSearchRows(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{search: theBugList})
	tracker := forgeTracker(t)

	// Act
	result, err := tracker.Search(t.Context(), "", 0)

	// Assert
	if err != nil || result.Total != 1 || len(result.Issues) != 1 {
		t.Fatalf("Search = %+v, %v; want one row", result, err)
	}

	if row := result.Issues[0]; row.Key != "42" || row.Summary != "the bug" || row.StatusCategory != jira.CategoryNew {
		t.Errorf("issue row = %+v, want key 42, its title and the open category", row)
	}
}

func TestTheForgeTrackerAnswersALenientSearchAsItsSearch(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{search: theBugList})
	tracker := forgeTracker(t)

	// Act
	result, err := tracker.SearchLenient(t.Context(), "key in (42, 7)", 0)

	// Assert
	if err != nil || len(result.Issues) != 1 || result.Issues[0].Key != "42" {
		t.Errorf("SearchLenient = %+v, %v; want the assigned issue 42", result, err)
	}
}

func TestTheForgeTrackerListsItsIssuesOnOnePage(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{search: theBugList})
	tracker := forgeTracker(t)

	// Act
	result, err := tracker.SearchAfter(t.Context(), "", jira.Cursor{})

	// Assert
	if err != nil || len(result.Issues) != 1 || result.Issues[0].Key != "42" || result.Next.More() {
		t.Errorf("SearchAfter = %+v, %v; want the assigned issue 42 on the one page there is", result, err)
	}
}

func TestTheForgeTrackersPageAfterTheFirstIsEmpty(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{search: theBugList})
	tracker := forgeTracker(t)

	// Act
	result, err := tracker.SearchAfter(t.Context(), "", jira.Cursor{After: "42", At: 0})

	// Assert
	if err != nil || len(result.Issues) != 0 || result.Next.More() {
		t.Errorf("SearchAfter = %+v, %v; want no issues and no page after", result, err)
	}
}

func TestTheForgeTrackerReadsAnIssueAsDetail(t *testing.T) {
	// Arrange
	installForgeCLI(t, "gh", forgeReplies{issue: theBugDetail})
	tracker := forgeTracker(t)

	// Act
	detail, err := tracker.Issue(t.Context(), "42")

	// Assert
	if err != nil || detail.Issue.Key != "42" || detail.Description != "it broke" || detail.Reporter != "ana" {
		t.Errorf("Issue = %+v, %v; want the body and author", detail, err)
	}
}

func TestTheForgeTrackerReadsAClosedIssueAsDone(t *testing.T) {
	// Arrange
	closed := strings.TrimSuffix(theBugDetail, "}") + `,"state":"closed"}`
	installForgeCLI(t, "gh", forgeReplies{issue: closed})
	tracker := forgeTracker(t)

	// Act
	detail, err := tracker.Issue(t.Context(), "42")

	// Assert
	if err != nil || detail.Issue.Status != "Closed" || detail.Issue.StatusCategory != jira.CategoryDone {
		t.Errorf("Issue = %+v, %v; want a closed issue in the done category", detail.Issue, err)
	}
}

func TestTheForgeTrackerClosesAnIssue(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{issue: theBugDetail})
	tracker := forgeTracker(t)

	// Act
	err := tracker.Transition(t.Context(), "42", jira.Transition{ID: transitionClose}, nil)
	// Assert
	if err != nil {
		t.Fatalf("Transition to close: %v", err)
	}

	args := ghStub.args()
	if !containsAll(args, "-X", "PATCH") || len(args) == 0 || !strings.Contains(args[len(args)-1], "/issues/42") {
		t.Errorf("gh was called as %v, want a PATCH closing issue 42", args)
	}
}

func TestTheForgeTrackerRejectsANonNumericKey(t *testing.T) {
	// No gh to route through and no token, so only a key read before connecting
	// is reported as the key it is.
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir())

	tracker := forgeTracker(t)

	const notANumber = "PROJ-1"

	cases := map[string]func() error{
		seamIssue: func() error {
			_, err := tracker.Issue(t.Context(), notANumber)

			return err
		},
		seamTransition: func() error {
			return tracker.Transition(t.Context(), notANumber, jira.Transition{ID: transitionClose}, nil)
		},
		seamComment: func() error {
			_, err := tracker.Comment(t.Context(), notANumber, "on it")

			return err
		},
		seamAssign: func() error { return tracker.Assign(t.Context(), notANumber, "ana") },
	}

	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			err := act()

			// Assert
			if err == nil || !strings.Contains(err.Error(), "not a forge issue number") {
				t.Errorf("%s = %v, want a key that is not a forge issue number reported", name, err)
			}

			if !errors.Is(err, jira.ErrNotFound) {
				t.Errorf("%s = %v, want it marked not-found so the web API answers 404", name, err)
			}
		})
	}
}

func TestTheForgeTrackerReportsAForgeThatCannotBeReached(t *testing.T) {
	// No gh to route through and no token, so the connection cannot be made.
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir())

	tracker := forgeTracker(t)

	cases := map[string]func() error{
		seamSearch: func() error {
			_, err := tracker.Search(t.Context(), "", 0)

			return err
		},
		seamIssue: func() error {
			_, err := tracker.Issue(t.Context(), "42")

			return err
		},
		seamTransition: func() error {
			return tracker.Transition(t.Context(), "42", jira.Transition{ID: transitionClose}, nil)
		},
	}

	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			err := act()

			// Assert
			if !errors.Is(err, forge.ErrNoToken) {
				t.Errorf("%s = %v, want the connect failure", name, err)
			}
		})
	}
}

func TestTheForgeTrackerReportsAForgeError(t *testing.T) {
	// The fake answers with an unreadable body, so the forge client's decode
	// fails and the seam must report it rather than swallow it.
	installForgeCLI(t, "gh", forgeReplies{search: "{", issue: "{"})
	tracker := forgeTracker(t)

	cases := map[string]func() error{
		seamSearch: func() error {
			_, err := tracker.Search(t.Context(), "", 0)

			return err
		},
		seamIssue: func() error {
			_, err := tracker.Issue(t.Context(), "42")

			return err
		},
	}

	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			err := act()

			// Assert
			if err == nil {
				t.Errorf("%s reported no error, want the forge's failure surfaced", name)
			}
		})
	}
}

func TestTheForgeTrackerOffersOnlyClose(t *testing.T) {
	// Arrange
	tracker := forgeTracker(t)

	// Act
	transitions, err := tracker.Transitions(t.Context(), "42")

	// Assert
	if err != nil || len(transitions) != 1 ||
		transitions[0].Name != "Close" || transitions[0].ToStatusCategory != jira.CategoryDone {
		t.Errorf("Transitions = %+v, %v; want a single Close to the done category", transitions, err)
	}
}

func TestTheTrackerPicksJiraWhenConfiguredAndTheForgeOtherwise(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		cfg         config.Config
		jiraBackend bool // the Jira-only AddWorklog seam is present for the Jira backend alone
	}{
		"Jira when it is configured": {
			cfg: config.Config{Jira: config.Jira{BaseURL: jiraAddress}}, jiraBackend: true,
		},
		"the forge otherwise": {cfg: config.Config{}, jiraBackend: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			where := onOrigin(t.TempDir(), githubRemote)

			// Act
			tracker := wired(t, tt.cfg, where, nil).Jira

			// Assert
			if tracker.Search == nil {
				t.Fatalf("the tracker for %q has no search", name)
			}

			if got := tracker.AddWorklog != nil; got != tt.jiraBackend {
				t.Errorf("the tracker for %q has the Jira-only AddWorklog seam = %v, want %v", name, got, tt.jiraBackend)
			}
		})
	}
}

func TestTheForgeTrackerReadsAnIssuesThread(t *testing.T) {
	// Arrange
	counted := strings.TrimSuffix(theBugDetail, "}") + `,"comments":2}`
	installForgeCLI(t, "gh", forgeReplies{issue: counted, comments: `[` +
		`{"user":{"login":"ana"},"body":"seen it","created_at":"2026-10-01T10:00:00Z"},` +
		`{"user":{"login":"ben"},"body":"me too","created_at":"2026-10-01T11:00:00Z"}]`})
	tracker := forgeTracker(t)

	// Act
	detail, err := tracker.Issue(t.Context(), "42")

	// Assert
	if err != nil || detail.CommentTotal != 2 || len(detail.Comments) != 2 ||
		detail.Comments[0].Author != "ana" || detail.Comments[1].Body != "me too" {
		t.Errorf("Issue = %+v, %v; want both comments, oldest first, of 2", detail.Comments, err)
	}
}

func TestTheForgeTrackerAsksForNoThreadWhenThereIsNone(t *testing.T) {
	// Arrange
	ghStub := installForgeCLI(t, "gh", forgeReplies{issue: theBugDetail})
	tracker := forgeTracker(t)

	// Act
	detail, err := tracker.Issue(t.Context(), "42")

	// Assert
	if err != nil || detail.CommentTotal != 0 || slices.ContainsFunc(ghStub.args(), func(arg string) bool {
		return strings.Contains(arg, "/comments")
	}) {
		t.Errorf("Issue = %+v, %v, gh called as %v; want no thread asked for", detail, err, ghStub.args())
	}
}

func TestJiraAloneRefusesACommentOnAForgeNumber(t *testing.T) {
	// Arrange
	// Jira's REST API takes an issue's numeric id as well as its key, so 42
	// sent there would post on whichever issue has that id.
	stand := &fakeJira{}
	cfg := config.Default()
	cfg.Jira = config.Jira{BaseURL: stand.serve(t), Token: jiraToken}
	tracker := wired(t, cfg, wiring.Workspace{Root: t.TempDir()}, nil).Jira

	// Act
	_, err := tracker.Comment(t.Context(), "42", "on it")

	// Assert
	if err == nil || len(stand.requests()) != 0 {
		t.Errorf("Comment(42) = %v, Jira asked %v; want it refused before Jira is asked", err, stand.requests())
	}
}

func TestTheForgeTrackerLinksNoPageForANonNumericKey(t *testing.T) {
	// Arrange
	// No gh to route through and no token, so only a key read before
	// connecting can answer.
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir())

	tracker := forgeTracker(t)

	// Act
	link := tracker.BrowseURL("PROJ-1")

	// Assert
	if link != "" {
		t.Errorf("BrowseURL(PROJ-1) = %q, want no page for a key that names no forge issue", link)
	}
}

// A link is built from the repository origin names, so it needs no token: an
// issue is linked even before the forge can be reached.
func TestTheForgeTrackerLinksAnIssueBeforeAnyTokenIsFound(t *testing.T) {
	// Arrange
	// No gh to route through and no token, so nothing could connect.
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir())

	tracker := forgeTracker(t)

	// Act
	link := tracker.BrowseURL("42")

	// Assert
	if link != "https://github.com/owner/repo/issues/42" {
		t.Errorf("BrowseURL(42) = %q, want the issue's page on the repository origin names", link)
	}
}

func TestTheForgeTrackerLinksNoPageWhereOriginNamesNoForge(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Config{Forge: config.Forge{CLI: true, Kind: githubKind, Host: hostGitHub}}
	tracker := wired(t, cfg, onOrigin(t.TempDir(), ""), nil).Jira

	// Act
	link := tracker.BrowseURL("42")

	// Assert
	if link != "" {
		t.Errorf("BrowseURL(42) = %q, want no page with no origin to name the repository", link)
	}
}

func TestTheForgeTrackerReportsACommentTheForgeAnsweredBadly(t *testing.T) {
	// Arrange
	// The fake answers the comment's post with an unreadable body, so the
	// forge client cannot say what was posted.
	installForgeCLI(t, "gh", forgeReplies{comments: "{"})
	tracker := forgeTracker(t)

	// Act
	posted, err := tracker.Comment(t.Context(), "42", "on it")

	// Assert
	if err == nil || posted != (jira.Comment{}) {
		t.Errorf("Comment(42) = %+v, %v; want the forge's failure surfaced and no comment", posted, err)
	}
}

func TestTheForgeTrackerReadsAnIssueWhoseThreadCannotBeRead(t *testing.T) {
	// Arrange
	// The thread is the detail's alone, so a thread the forge answers badly
	// leaves the issue read, under the forge's own count of its comments.
	counted := strings.TrimSuffix(theBugDetail, "}") + `,"comments":2}`
	installForgeCLI(t, "gh", forgeReplies{issue: counted, comments: "{"})
	tracker := forgeTracker(t)

	// Act
	detail, err := tracker.Issue(t.Context(), "42")

	// Assert
	if err != nil || detail.Issue.Key != "42" || detail.CommentTotal != 2 || len(detail.Comments) != 0 {
		t.Errorf("Issue = %+v, %v; want issue 42 read, with no thread under its count of 2", detail, err)
	}
}

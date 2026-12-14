// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tui"
)

// issue builds a fixture row. A function rather than package variables, which
// gochecknoglobals forbids in tests as well.
func issue(key, summary string, category jira.StatusCategory) jira.Issue {
	return jira.Issue{Key: jira.Key(key), Summary: summary, Status: "In Progress", StatusCategory: category}
}

// assigned is a search that finds exactly these issues.
func assigned(issues ...jira.Issue) func(startAt int) (jira.SearchResult, error) {
	return func(int) (jira.SearchResult, error) {
		return jira.SearchResult{Issues: issues, Total: len(issues)}, nil
	}
}

// searching is an interface whose only outside dependency is this search, its
// waits on the harness's fake clock.
func searching(search func(startAt int) (jira.SearchResult, error)) tui.Deps {
	return tui.Deps{
		Jira: seams.Jira{Search: ignoreJQL(search)}, After: fakeAfter, Credentials: config.CredentialStoreFiles,
	}
}

// ignoreJQL adapts a search that does not care which view it answers to the
// seam, which passes the active view's JQL.
func ignoreJQL(
	search func(startAt int) (jira.SearchResult, error),
) func(context.Context, string, int) (jira.SearchResult, error) {
	return func(_ context.Context, _ string, startAt int) (jira.SearchResult, error) { return search(startAt) }
}

// failing is a search that fails with err.
func failing(err error) func(startAt int) (jira.SearchResult, error) {
	return func(int) (jira.SearchResult, error) {
		return jira.SearchResult{Issues: nil, Total: 0}, err
	}
}

// started runs the model's Init commands and feeds their messages back in, which
// is what Bubble Tea does at start.
func started(t *testing.T, model tui.Model) tui.Model {
	t.Helper()

	cmd := model.Init()
	if cmd == nil {
		t.Fatal("Init returned no command, want the loads started")
	}

	return deliver(t, model, cmd)
}

// deliver runs a command — every command in a batch — and feeds each message
// back in, as Bubble Tea does. The commands that follow are not run: a test
// runs those when it wants them.
func deliver(t *testing.T, model tui.Model, cmd tea.Cmd) tui.Model {
	t.Helper()

	msg := cmd()

	batch, isBatch := msg.(tea.BatchMsg)
	if !isBatch {
		next, _ := model.Update(msg)

		return concrete(t, next)
	}

	for _, each := range batch {
		if each != nil {
			model = deliver(t, model, each)
		}
	}

	return model
}

// issuesScreen is a started model with a search, at a size that shows the rail.
func issuesScreen(t *testing.T, search func(startAt int) (jira.SearchResult, error)) tui.Model {
	t.Helper()

	return started(t, sized(t, tui.New(completeConfig(), nil, searching(search)), 120, 40))
}

func TestIssuesPaneSaysLoadingBeforeTheSearchAnswers(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := searching(assigned(issue("OPS-1", "Fix login", jira.CategoryNew)))

	// Act
	view := sized(t, tui.New(completeConfig(), nil, deps), 120, 40).View().Content

	// Assert
	// Other panes are loading too; the heavy border is the Issues pane's own.
	requireScreen(t, view, focused("1 Issues"), "┃ ◐ reading…")
	refuseScreen(t, view, "OPS-1")
}

func TestInitSearchesOnlyWhenItsCommandRuns(t *testing.T) {
	t.Parallel()

	// Arrange
	var searched atomic.Bool

	search := func(int) (jira.SearchResult, error) {
		searched.Store(true)

		return jira.SearchResult{Issues: nil, Total: 0}, nil
	}

	model := tui.New(completeConfig(), nil, searching(search))

	// Act: build the command
	cmd := model.Init()

	// Assert: nothing has searched yet
	// Building the command must not block on the network: Bubble Tea runs it
	// off the update loop, which is what keeps the screen responsive.
	if searched.Load() {
		t.Fatal("Init ran the search itself, want it deferred to the command")
	}

	// Act: run it
	cmd()

	// Assert: now it has
	if !searched.Load() {
		t.Error("running Init's command did not search")
	}
}

func TestIssuesPaneListsTheAssignedIssues(t *testing.T) {
	t.Parallel()

	// Arrange
	search := assigned(
		issue("OPS-1", "Fix login", jira.CategoryIndeterminate), issue("OPS-2", "Rotate keys", jira.CategoryNew))

	// Act
	view := issuesScreen(t, search).View().Content

	// Assert
	// The first row is selected, and its glyph carries the status by shape.
	requireScreen(t, view, "▸ ◐ OPS-1 In Progress Fix login", "○ OPS-2 In Progress Rotate")
}

func TestSlashFiltersTheIssueListAsYouType(t *testing.T) {
	t.Parallel()

	// Arrange
	listed := issuesScreen(t, assigned(
		issue("OPS-1", "Fix login", jira.CategoryIndeterminate), issue("OPS-2", "Rotate keys", jira.CategoryNew)))

	// Act: open the filter and narrow to the second issue
	filtered := typing(t, listed, "/", "R", "o", "t")

	// Assert: only the match shows, and the filter is on the bottom row
	requireScreen(t, filtered.View().Content, "OPS-2 In Progress Rotate", "search: Rot")
	refuseScreen(t, filtered.View().Content, "OPS-1")

	// Act: esc restores the full list
	restored := typing(t, filtered, keyEsc)

	// Assert: the whole list is back and the filter row is gone
	requireScreen(t, restored.View().Content, "OPS-1 In Progress Fix login", "OPS-2 In Progress Rotate")
	refuseScreen(t, restored.View().Content, "filter:")
}

func TestFilteringToNothingSaysSoAndBackspaceWidensIt(t *testing.T) {
	t.Parallel()

	// Arrange
	listed := issuesScreen(t, assigned(
		issue("OPS-1", "Fix issue", jira.CategoryIndeterminate), issue("OPS-2", "Fix bug", jira.CategoryNew)))

	// Act: narrow past any match
	empty := typing(t, listed, "/", "F", "i", "x", "z")

	// Assert: the list says nothing matches
	requireScreen(t, empty.View().Content, "no issue matches the filters")

	// Act: backspace back to a match
	widened := typing(t, empty, keyBackspace)

	// Assert: both issues return under the shorter filter
	requireScreen(t, widened.View().Content, "OPS-1 In Progress Fix issue", "OPS-2 In Progress Fix bug", "search: Fix")
}

func TestArrowsMoveAndEnterKeepsTheFilter(t *testing.T) {
	t.Parallel()

	// Arrange
	listed := issuesScreen(t, assigned(
		issue("OPS-1", "Fix issue", jira.CategoryIndeterminate), issue("OPS-2", "Fix bug", jira.CategoryNew)))

	// Act
	result := typing(t, listed, "/", "F", "i", "x", "down", "enter")

	// Assert
	requireScreen(t, result.View().Content, "▸ ○ OPS-2 In Progress Fix bug", "search: Fix")
}

// firstOpsRow is the first of manyIssues' rows, selected.
const firstOpsRow = "▸ ○ OPS-1"

// manyIssues builds count numbered issue rows.
func manyIssues(count int) []jira.Issue {
	issues := make([]jira.Issue, 0, count)
	for index := 1; index <= count; index++ {
		issues = append(issues, issue(fmt.Sprintf("OPS-%d", index), "work", jira.CategoryNew))
	}

	return issues
}

func TestLoadMoreKeyPagesWithoutScrollingToTheEnd(t *testing.T) {
	t.Parallel()

	// Arrange
	world := newWorld()
	world.pageSize = 3
	world.issues = manyIssues(5)

	// Act: open the list, wide enough for the footer to hold every key it offers
	listed := world.live(t, 200, 40)

	// Assert: the truncated list offers the load-more key
	requireScreen(t, listed.View().Content, "showing 3 of 5", "more")

	// Act: load the next page with the key, from the top of the list
	paged := typing(t, listed, "ctrl+n")

	// Assert: the whole list is loaded now
	refuseScreen(t, paged.View().Content, "showing 3 of 5")

	if searches := len(world.asked("search")); searches < 2 {
		t.Errorf("searched %d time(s), want a second page loaded by the key", searches)
	}
}

func TestReachingTheEndOfATruncatedListLoadsTheNextPage(t *testing.T) {
	t.Parallel()

	// Arrange
	world := newWorld()
	world.pageSize = 3
	world.issues = manyIssues(5)

	// Act: open the list
	listed := world.live(t, 120, 40)

	// Assert: only the first page is loaded, and the count says so
	requireScreen(t, listed.View().Content, "showing 3 of 5")

	// Act: move to the end of the loaded page
	paged := typing(t, listed, "j", "j")

	// Assert: the next page loaded, and the count now covers the whole list
	refuseScreen(t, paged.View().Content, "showing 3 of 5")

	if searches := len(world.asked("search")); searches < 2 {
		t.Errorf("searched %d time(s), want a second page loaded at the end", searches)
	}
}

func TestReachingTheEndOfAFilteredTruncatedListLoadsTheNextPage(t *testing.T) {
	t.Parallel()

	// Arrange
	// The first page holds OPS-1, OPS-2 and OPS-3, and the filter keeps the
	// first and the last of them.
	world := newWorld()
	world.pageSize = 3
	world.issues = manyIssues(5)
	world.issues[1].Summary = "other"
	filtered := typing(t, world.live(t, 120, 40), "/", "w", "o", "r", "k", keyEnter)

	// Act
	paged := typing(t, filtered, "j")

	// Assert
	refuseScreen(t, paged.View().Content, "showing 3 of 5")

	if searches := len(world.asked("search")); searches < 2 {
		t.Errorf("searched %d time(s), want a second page loaded at the end of the filtered list", searches)
	}
}

func TestClickingTheLastLoadedIssueLoadsTheNextPage(t *testing.T) {
	t.Parallel()

	// Arrange
	world := newWorld()
	world.pageSize = 3
	world.issues = manyIssues(5)
	listed := world.live(t, 120, 40)

	// Act
	// The rail's third issue row, OPS-3, is row 4.
	paged := click(t, listed, 5, 4)

	// Assert
	refuseScreen(t, paged.View().Content, "showing 3 of 5")

	if searches := len(world.asked("search")); searches < 2 {
		t.Errorf("searched %d time(s), want a second page loaded on a click at the end", searches)
	}
}

func TestIssuesPaneSaysWhenAViewIsEmpty(t *testing.T) {
	t.Parallel()

	// Act
	view := issuesScreen(t, assigned()).View().Content

	// Assert
	// The text names no particular query: a view may be a sprint or a filter,
	// not only the issues assigned to you.
	requireScreen(t, view, "no issues in this view")
}

func TestIssuesPaneFailsWithoutTakingTheScreenDown(t *testing.T) {
	t.Parallel()

	// Act
	view := issuesScreen(t, failing(jira.ErrUnauthorized)).View().Content

	// Assert
	// The pane shows its failure, and the detail the reason, where there is
	// room to read it.
	requireScreen(t, view, "✗ failed", "the credential was not accepted")

	// Everything else is still there: one service failing is one pane's problem.
	requireScreen(t, view, devChannel, "bearer token", "5 Slack", "quit")
}

func TestJAndKMoveTheSelectionAndStopAtTheEnds(t *testing.T) {
	t.Parallel()

	const secondSelected = "▸ ○ OPS-2"

	cases := map[string]struct {
		keys []string
		want string
	}{
		"j moves down":           {keys: []string{"j"}, want: secondSelected},
		"down arrow moves down":  {keys: []string{"down"}, want: secondSelected},
		"k moves back up":        {keys: []string{"j", "j", "k"}, want: secondSelected},
		"up arrow moves up":      {keys: []string{"j", "up"}, want: firstOpsRow},
		"it stops at the bottom": {keys: []string{"j", "j", "j", "j"}, want: "▸ ○ OPS-3"},
		"it stops at the top":    {keys: []string{"k", "k"}, want: firstOpsRow},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			screen := issuesScreen(t, assigned(
				issue("OPS-1", "First", jira.CategoryNew),
				issue("OPS-2", "Second", jira.CategoryNew),
				issue("OPS-3", "Third", jira.CategoryNew),
			))

			// Act
			view := press(t, screen, tt.keys...).View().Content

			// Assert
			requireScreen(t, view, tt.want)
		})
	}
}

func TestListKeysDoNothingOffTheIssuesPane(t *testing.T) {
	t.Parallel()

	// Arrange
	screen := issuesScreen(t,
		assigned(issue("OPS-1", "First", jira.CategoryNew), issue("OPS-2", "Second", jira.CategoryNew)))

	// Act
	// Focus Branch, press j, come back.
	view := press(t, screen, "2", "j", "1").View().Content

	// Assert
	requireScreen(t, view, firstOpsRow)
	refuseScreen(t, view, "▸ ○ OPS-2")
}

func TestTheListScrollsToKeepTheSelectionVisible(t *testing.T) {
	t.Parallel()

	// Arrange
	// More issues than the tallest rail has rows.
	issues := make([]jira.Issue, 0, 60)
	for index := 1; index <= 60; index++ {
		issues = append(issues, issue(fmt.Sprintf("OPS-%d", index), "work", jira.CategoryNew))
	}

	screen := issuesScreen(t, assigned(issues...))

	// Act
	view := press(t, screen, slices.Repeat([]string{"j"}, 59)...).View().Content

	// Assert
	requireScreen(t, view, "▸ ○ OPS-60")
	refuseScreen(t, view, "○ OPS-1 In Progress work")
}

func TestAnUnrecognizedStatusCategoryStillRenders(t *testing.T) {
	t.Parallel()

	// Act
	view := issuesScreen(t, assigned(issue("OPS-1", "Custom", jira.CategoryUnknown))).View().Content

	// Assert
	requireScreen(t, view, "· OPS-1")
}

func TestTheDetailShowsTheSelectedIssue(t *testing.T) {
	t.Parallel()

	// Arrange
	screen := issuesScreen(t,
		assigned(issue("OPS-1", "Fix login", jira.CategoryNew), issue("OPS-2", "Rotate keys", jira.CategoryNew)))

	// Act
	view := press(t, screen, "j").View().Content

	// Assert
	// The rail lists both; only the detail box opens on an issue's key.
	requireScreen(t, view, "│ OPS-2 Rotate keys", "In Progress")
	refuseScreen(t, view, "│ OPS-1 Fix login")
}

func TestTheDetailSaysWhenTheListIsCapped(t *testing.T) {
	t.Parallel()

	// Arrange
	capped := func(int) (jira.SearchResult, error) {
		return jira.SearchResult{Issues: []jira.Issue{issue("OPS-1", "One", jira.CategoryNew)}, Total: 73}, nil
	}

	// Act
	view := issuesScreen(t, capped).View().Content

	// Assert
	requireScreen(t, view, "showing 1 of 73")
}

func TestANarrowTerminalShowsTheListFullWidth(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := searching(
		assigned(issue("OPS-1", "Fix login", jira.CategoryNew), issue("OPS-2", "Rotate keys", jira.CategoryNew)))

	// Act
	view := started(t, sized(t, tui.New(completeConfig(), nil, deps), 79, 30)).View().Content

	// Assert
	// With no rail, the focused pane's own content takes the whole body — here
	// the list, not the selected issue's detail.
	requireScreen(t, view, "▸ ○ OPS-1 In Progress Fix login", "○ OPS-2 In Progress Rotate")
}

func TestTheAnswerRendersTheSameWhicheverArrivesFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	search := assigned(issue("OPS-1", "Fix login", jira.CategoryNew))

	// Act
	// Bubble Tea gives no ordering guarantee between the size and the answer.
	sizedFirst := started(t, sized(t, tui.New(completeConfig(), nil, searching(search)), 120, 40)).View().Content
	answerFirst := sized(t, started(t, tui.New(completeConfig(), nil, searching(search))), 120, 40).View().Content

	// Assert
	requireScreen(t, sizedFirst, "▸ ○ OPS-1 In Progress Fix login")

	if sizedFirst != answerFirst {
		t.Errorf("the order of size and answer changed the screen:\n%s\n---\n%s", sizedFirst, answerFirst)
	}
}

func TestRRefreshesTheIssues(t *testing.T) {
	t.Parallel()

	// Arrange
	refreshing := newWorld()
	model := refreshing.live(t, 120, 40)
	before := len(refreshing.asked("search"))

	// Act
	typing(t, model, "r")

	// Assert
	if searches := len(refreshing.asked("search")); searches != before+1 {
		t.Errorf("searched %d times, want once more than the %d before r", searches, before)
	}
}

func TestTheEndKeysJumpToTheEndsOfTheIssueList(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		from []string
		key  string
		want string
	}{
		"end selects the last loaded issue": {key: keyEnd, want: "▸ ○ OPS-5"},
		"G selects the last loaded issue":   {key: "G", want: "▸ ○ OPS-5"},
		"home selects the first issue":      {from: []string{"j", "j", "j"}, key: keyHome, want: firstOpsRow},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			world := newWorld()
			world.issues = manyIssues(5)
			listed := typing(t, world.live(t, 120, 40), tt.from...)

			// Act
			jumped := typing(t, listed, tt.key)

			// Assert
			requireScreen(t, jumped.View().Content, tt.want)
		})
	}
}

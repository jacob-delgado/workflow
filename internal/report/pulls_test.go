// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report_test

import (
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/report"
)

// openPull is an open pull request with conflicts to resolve.
func openPull() forge.PullRequest {
	return forge.PullRequest{
		Number: 42, URL: "https://github.com/owner/repo/pull/42", Title: "Redact tokens",
		State: forge.StateOpen, Mergeable: forge.MergeConflicts, Approvals: 1,
	}
}

func TestAPullRequestSaysHowItStandsInTheWiresWords(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.Pull(openPull())

	// Assert
	if shaped.Number != 42 || shaped.State != api.PullRequestStateOpen ||
		shaped.Mergeable != api.PullRequestMergeableConflicts || shaped.Approvals != 1 {
		t.Errorf("pull = %+v, want #42 open, with conflicts and one approval", shaped)
	}
}

func TestACheckLeavesOutWhatTheForgeDidNotSay(t *testing.T) {
	t.Parallel()

	// Arrange
	status := forge.CI{
		State: forge.CIPassed, Total: 1, Done: 1, Checks: []forge.Check{{Name: "lint", State: forge.CIPassed}},
	}

	// Act
	shaped := report.CI(status)

	// Assert
	check := shaped.Checks[0]
	if check.ID != nil || check.Stage != nil || check.Reason != nil || check.LogAvailable != nil {
		t.Errorf("check = %+v, want no id, stage, reason or log", check)
	}
}

func TestAFailedCheckSaysWhyAndWhereItsLogIs(t *testing.T) {
	t.Parallel()

	// Arrange
	failed := forge.Check{
		ID: "7", Name: "test", State: forge.CIFailed, Stage: "verify", Reason: "exit 1", LogAvailable: true,
	}
	status := forge.CI{State: forge.CIFailed, Total: 1, Done: 1, Failed: 1, Checks: []forge.Check{failed}}

	// Act
	shaped := report.CI(status)

	// Assert
	check := shaped.Checks[0]
	if check.ID == nil || *check.ID != "7" || check.Reason == nil || *check.Reason != "exit 1" ||
		check.LogAvailable == nil || !*check.LogAvailable || shaped.State != report.CIState(forge.CIFailed) {
		t.Errorf("CI = %+v, check %+v, want failed check 7 with its reason and log", shaped, check)
	}
}

func TestAReviewWithNoPullRequestFoundCarriesNone(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.Review(report.ReviewRead{Found: false, Pull: openPull()})

	// Assert
	if shaped.Found || shaped.Pull != nil || shaped.Ci != nil {
		t.Errorf("review = %+v, want nothing found", shaped)
	}
}

func TestAReviewWhoseCIWasNotReadCarriesNoCI(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.Review(report.ReviewRead{Found: true, Pull: openPull()})

	// Assert
	if !shaped.Found || shaped.Pull == nil || shaped.Pull.Number != 42 || shaped.Ci != nil {
		t.Errorf("review = %+v, want #42 with no CI", shaped)
	}
}

func TestAReviewCarriesTheCIItRead(t *testing.T) {
	t.Parallel()

	// Arrange
	status := forge.CI{State: forge.CIRunning}

	// Act
	shaped := report.Review(report.ReviewRead{Found: true, Pull: openPull(), CI: &status})

	// Assert
	if shaped.Ci == nil || shaped.Ci.State != report.CIState(forge.CIRunning) {
		t.Errorf("review CI = %+v, want running", shaped.Ci)
	}
}

// openedAt is a moment on a day in March, the later the larger day is.
func openedAt(day int) time.Time {
	return time.Date(2026, time.March, day, 9, 0, 0, 0, time.UTC)
}

func TestAReviewQueueListsTheLongestWaitingFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	queue := forge.ReviewQueue{Requests: []forge.ReviewRequest{
		{Number: 2, OpenedAt: openedAt(2)}, {Number: 1, OpenedAt: openedAt(1)},
	}, Truncated: true}

	// Act
	shaped := report.ReviewQueue(queue)

	// Assert
	if !shaped.Available || !shaped.Truncated || len(shaped.Requests) != 2 || shaped.Requests[0].Number != 1 {
		t.Errorf("queue = %+v, want #1 first, available and truncated", shaped)
	}
}

func TestNoReviewQueueIsUnavailableAndEmptyNotNull(t *testing.T) {
	t.Parallel()

	// Act
	shaped := report.NoReviewQueue()

	// Assert
	if shaped.Available || shaped.Requests == nil || shaped.FacetOrder == nil {
		t.Errorf("queue = %+v, want unavailable with empty lists", shaped)
	}
}

func TestAStatusChangeCarriesTheFieldsItNeeds(t *testing.T) {
	t.Parallel()

	// Arrange
	moves := []jira.Transition{{
		ID: "31", Name: "Resolve", ToStatus: "Done", ToStatusCategory: jira.CategoryDone,
		Fields: []jira.Field{{
			ID: "resolution", Name: "Resolution", Kind: jira.FieldOption, Options: []jira.Option{{ID: "1", Name: "Fixed"}},
		}},
	}}

	// Act
	changes := report.StatusChanges(moves)

	// Assert
	field := changes[0].Fields[0]
	if changes[0].ToStatusCategory != api.StatusCategoryDone || field.Kind != api.StatusChangeFieldKindOption ||
		len(field.Options) != 1 || field.Options[0].Name != "Fixed" {
		t.Errorf("changes = %+v, want Resolve to Done needing a resolution of Fixed", changes)
	}
}

func TestNoStatusChangeIsAnEmptyListNotNull(t *testing.T) {
	t.Parallel()

	// Act
	changes := report.StatusChanges(nil)

	// Assert
	if changes == nil || len(changes) != 0 {
		t.Errorf("StatusChanges(nil) = %#v, want an empty list", changes)
	}
}

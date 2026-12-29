// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jira"
)

// framesOf is how many allocations drawing one more frame of the issue's
// detail takes, its description and its one comment's body each long words
// long, once the first frame has drawn it.
func framesOf(t *testing.T, long int) float64 {
	t.Helper()

	w := newWorld()
	w.detail.Description = strings.Repeat("a description word ", long)
	body := strings.Repeat("a comment word ", long)
	w.detail.Comments = []jira.Comment{{Author: reporter, Body: body, Created: testNow()}}
	w.detail.CommentTotal = 1
	model := w.live(t, 120, 40)
	_ = model.View()

	return testing.AllocsPerRun(5, func() { _ = model.View() })
}

//nolint:paralleltest // AllocsPerRun counts this test's allocations alone, so it runs by itself
func TestALongIssueIsWrappedOncePerWidthNotOnEveryFrame(t *testing.T) {
	// Arrange
	short := framesOf(t, 10)

	// Act
	long := framesOf(t, 20000)

	// Assert
	if long > short*2 {
		t.Errorf("a frame of a long issue allocates %.0f times, a short one's %.0f; want a frame's work "+
			"no longer growing with the issue's text", long, short)
	}
}

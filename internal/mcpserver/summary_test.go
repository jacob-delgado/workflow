// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// summaryDay is the day the tests' summaries are read on.
func summaryDay() time.Time {
	return time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
}

func TestSummaryDatesMatchTheirSchema(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := readDeps(trackerSeams())
	deps.Now = summaryDay
	session := serve(t, deps)

	// Act
	result := call(t, session, "summary", map[string]any{"from": "2026-12-01", "to": "2026-12-02"})

	// Assert
	answer := structured[struct {
		Summary struct {
			From  string `json:"from"`
			To    string `json:"to"`
			Today string `json:"today"`
		} `json:"summary"`
	}](t, result)

	if answer.Summary.From != "2026-12-01" || answer.Summary.To != "2026-12-02" || answer.Summary.Today != "2026-12-03" {
		t.Errorf("summary = %+v (failure %q), want 2026-12-01 to 2026-12-02, read 2026-12-03",
			answer.Summary, failure(result))
	}
}

func TestSummaryRefusesAPeriodItCannotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := readDeps(trackerSeams())
	deps.Now = summaryDay
	session := serve(t, deps)

	// Act
	result := call(t, session, "summary", map[string]any{"from": "yesterday"})

	// Assert
	if !strings.Contains(failure(result), "period") {
		t.Errorf("summary from yesterday failed %q, want the period refused", failure(result))
	}
}

func TestSummaryMarksWhatOthersWroteUntrusted(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := readDeps(trackerSeams())
	deps.Now = summaryDay
	session := serve(t, deps)

	// Act
	result := call(t, session, "summary", map[string]any{})

	// Assert
	answer := structured[struct {
		Untrusted []string `json:"untrusted"`
	}](t, result)

	const items = "summary.years[].months[].days[].hours[].items[]."
	for _, field := range []string{"summary.text", items + "title", items + "repository", items + "url"} {
		if !slices.Contains(answer.Untrusted, field) {
			t.Errorf("untrusted = %v, want it to name %s", answer.Untrusted, field)
		}
	}
}

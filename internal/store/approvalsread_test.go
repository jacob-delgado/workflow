// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/store"
)

// unscannablePending puts a view in the parked writes' place whose one row,
// under plantedID, holds a pull request no integer reads back as.
func unscannablePending() []statement {
	return []statement{
		dropped("pending_write"),
		table(`CREATE VIEW pending_write AS SELECT '` + plantedID + `' AS id,
			'2026-09-22T11:30:00.000000000Z' AS parked_at, 'r' AS repo, 'web' AS surface, 'a' AS actor,
			'announce' AS write_name, '#team' AS channel, 'ready' AS text, '' AS via, 'seven' AS pull,
			'h' AS head, 'ready' AS moment, 0 AS when_ci_passes, '' AS method, 'waiting' AS decision,
			NULL AS decided_at`),
	}
}

func TestAParkedWriteThatDoesNotScanIsReportedNotTrusted(t *testing.T) {
	t.Parallel()

	for name, read := range map[string]func(t *testing.T, kept store.Store) error{
		"waiting": func(t *testing.T, kept store.Store) error {
			t.Helper()

			_, err := kept.PendingWrites(t.Context(), theTime())

			return err
		},
		"by its id": func(t *testing.T, kept store.Store) error {
			t.Helper()

			_, _, err := kept.Parked(t.Context(), plantedID)

			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			kept := store.New(dir, store.ModeWrites)
			parkedOnce(t, kept)

			for _, each := range unscannablePending() {
				execAudit(t, dir, each.query, each.args...)
			}

			// Act
			err := read(t, kept)

			// Assert
			if err == nil || !strings.Contains(err.Error(), parkedRead) {
				t.Errorf("err = %v, want the row that does not scan reported by %q", err, parkedRead)
			}
		})
	}
}

func TestADryRunsStoreWithNoAuditYetHoldsNoParkedWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites).ReadOnly()

	// Act
	waiting, waitErr := kept.PendingWrites(t.Context(), theTime())
	_, found, foundErr := kept.Parked(t.Context(), plantedID)

	// Assert
	if waitErr != nil || len(waiting) != 0 || foundErr != nil || found {
		t.Errorf("PendingWrites = %+v, %v; Parked found %v, %v; want none, and no error",
			waiting, waitErr, found, foundErr)
	}
}

func TestNothingIsDecidedWithTheStoreOff(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeOff)

	// Act
	_, err := kept.Decide(t.Context(), store.Approval{ID: plantedID, Decision: store.Rejected, At: theTime()})

	// Assert
	if !errors.Is(err, store.ErrNothingParks) {
		t.Errorf("Decide = %v, want store.ErrNothingParks", err)
	}
}

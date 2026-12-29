// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store_test

// The parked writes live in audit.db, outside the process, so these tests
// hand each method what it may find there instead of what Park made: a table
// without its columns, one whose trigger refuses a write, a row of no shape
// Park keeps, and a row that fails as it is read.

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/store"
)

// plantedID is the id of a write planted in the table as another program
// would, which the failure tables' calls read and decide.
const plantedID = "planted-1"

// parkedRead is the store's words for a read of one parked write.
const parkedRead = "reading a parked write"

// parkedOnce parks one write in kept, which makes the table.
func parkedOnce(t *testing.T, kept store.Store) {
	t.Helper()

	parked(t, kept, announcement())
}

// parkedLongAgo parks one write past retention in kept, for the next park
// to prune.
func parkedLongAgo(t *testing.T, kept store.Store) {
	t.Helper()

	stale := announcement()
	stale.ParkedAt = theTime().Add(-2 * store.AuditRetention)
	parked(t, kept, stale)
}

// hollowPending puts a table holding parked_at alone in the parked writes'
// place, which every open, finding a table there, leaves as it is.
func hollowPending() []statement {
	return []statement{dropped("pending_write"), table(`CREATE TABLE pending_write (parked_at TEXT)`)}
}

// planted is a waiting write under plantedID, parked at theTime, with column
// set to value in place of what Park would keep there.
func planted(column string, value any) statement {
	columns := []string{
		"id", "parked_at", "repo", "surface", "actor", "write_name", "channel", "text", "via", "pull", "head",
		"moment", "when_ci_passes", "method", "decision", "decided_at",
	}
	args := []any{
		plantedID, "2026-09-22T12:00:00.000000000Z", repo, "mcp", "agent", "announce", "#team",
		"ready to review", "slack over user token", 7, plantedHead, readyMoment, false, "", "waiting", nil,
	}
	args[slices.Index(columns, column)] = value

	return statement{
		query: `INSERT INTO pending_write (` + strings.Join(columns, ", ") + `) VALUES (` +
			strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", ") + `)`,
		args: args,
	}
}

// failingPending puts a view in the parked writes' place whose rows, one
// per id given, read until the one at the smallest integer, which fails as
// it is read: SQLite reads a query's first row as the query starts, so a
// later one fails while the read is under way.
func failingPending(rows string) []statement {
	return []statement{
		dropped("pending_write"),
		table(`CREATE TABLE planted_rows (id TEXT, parked_at TEXT, number INTEGER)`),
		{query: `INSERT INTO planted_rows (id, parked_at, number) VALUES ` + rows, args: []any{smallestInteger}},
		table(`CREATE VIEW pending_write AS SELECT id, parked_at, 'r' AS repo, 'web' AS surface, 'a' AS actor,
			'announce' AS write_name, '#team' AS channel, 'ready' AS text, 'slack over user token' AS via,
			CASE WHEN abs(number) > 0 THEN 7 END AS pull, 'h' AS head, 'ready' AS moment, 0 AS when_ci_passes,
			'' AS method,
			'waiting' AS decision, NULL AS decided_at FROM planted_rows`),
	}
}

func TestATamperedPendingTableIsReportedNotTrusted(t *testing.T) {
	t.Parallel()

	cases := map[string]tamperedKept{
		"a write parked in a table without its columns": {
			before: parkedOnce, tamper: hollowPending(), call: park, step: "parking a write",
		},
		"writes waiting read from a table without its columns": {
			before: parkedOnce, tamper: hollowPending(), call: pendingWrites, step: "reading the parked writes",
		},
		"a write read from a table without its columns": {
			before: parkedOnce, tamper: hollowPending(), call: parkedWrite, step: parkedRead,
		},
		"a decision in a table without its columns": {
			before: parkedOnce, tamper: hollowPending(), call: decide, step: parkedRead,
		},
		"a write parked in a table that refuses it": {
			before: parkedOnce, tamper: []statement{refusing("INSERT", "pending_write")}, call: park,
			step: "parking a write",
		},
		"writes pruned from a table that refuses it": {
			before: parkedLongAgo, tamper: []statement{refusing("DELETE", "pending_write")}, call: park,
			step: "pruning the parked writes",
		},
		"a decision in a table that refuses it": {
			before: parkedOnce, tamper: []statement{planted("id", plantedID), refusing("UPDATE", "pending_write")},
			call: decide, step: "deciding a parked write",
		},
		"writes waiting whose second row fails as it is read": {
			before: parkedOnce,
			tamper: failingPending(`('first', '2026-09-22T11:30:00.000000000Z', 1),
				('second', '2026-09-22T11:40:00.000000000Z', ?)`),
			call: pendingWrites, step: "reading the parked writes",
		},
		"a write whose row fails as it is read": {
			before: parkedOnce,
			tamper: failingPending(`('` + plantedID + `', '2026-09-22T11:30:00.000000000Z', ?)`),
			call:   parkedWrite, step: parkedRead,
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			kept := store.New(dir, store.ModeWrites)
			testCase.before(t, kept)

			for _, each := range testCase.tamper {
				execAudit(t, dir, each.query, each.args...)
			}

			// Act
			readBack, err := testCase.call(t.Context(), kept)

			// Assert
			if err == nil || !strings.Contains(err.Error(), testCase.step) || readBack {
				t.Errorf("err = %v, read back %v; want the tampered table reported by %q and nothing read",
					err, readBack, testCase.step)
			}
		})
	}
}

func TestAParkedWriteOfAnotherShapeIsLeftOut(t *testing.T) {
	t.Parallel()

	cases := map[string]statement{
		"no id":                        planted("id", ""),
		"no write named":               planted("write_name", ""),
		"a time that does not read":    planted("parked_at", "yesterday"),
		"a decision of no kind":        planted("decision", "maybe"),
		"a decision's time unreadable": planted("decided_at", "later"),
	}

	for name, row := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			kept := store.New(dir, store.ModeWrites)
			parkedOnce(t, kept)
			execAudit(t, dir, `DELETE FROM pending_write`)
			execAudit(t, dir, row.query, row.args...)

			// Act
			waiting, err := kept.PendingWrites(t.Context(), theTime())
			_, found, foundErr := kept.Parked(t.Context(), plantedID)

			// Assert
			if err != nil || len(waiting) != 0 || foundErr != nil || found {
				t.Errorf("PendingWrites = %+v, %v; Parked found %v, %v; want the row left out, and no error",
					waiting, err, found, foundErr)
			}
		})
	}
}

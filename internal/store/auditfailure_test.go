// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store_test

// The audit lives outside the process as the other files do, so these tests
// hand its record and its read what they may find there instead of what the
// store made: a table without its columns, one whose trigger refuses a write,
// a row of no shape a scan can read, and a row that fails as it is read.

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/store"
)

// recordedOnce records one write in kept, which makes the audit file.
func recordedOnce(t *testing.T, kept store.Store) {
	t.Helper()

	record(t, kept, transitioned())
}

// recordedLongAgo records one write past retention in kept, for the next
// record to prune.
func recordedLongAgo(t *testing.T, kept store.Store) {
	t.Helper()

	stale := transitioned()
	stale.At = theTime().Add(-2 * store.AuditRetention)
	record(t, kept, stale)
}

// hollowAudit puts a table holding made_at alone in the write audit's place,
// which every open, finding a table there, leaves as it is.
func hollowAudit() []statement {
	return []statement{dropped("write_audit"), table(`CREATE TABLE write_audit (made_at TEXT)`)}
}

func TestATamperedAuditIsReportedNotTrusted(t *testing.T) {
	t.Parallel()

	cases := map[string]tamperedKept{
		"writes read from a table without its columns": {
			before: recordedOnce, tamper: hollowAudit(), call: writesSince, step: "reading the writes recorded",
		},
		"a write recorded in a table without its columns": {
			before: recordedOnce, tamper: hollowAudit(), call: recordWrite, step: "recording a write",
		},
		"a write recorded in a table that refuses it": {
			before: recordedOnce, tamper: []statement{refusing("INSERT", "write_audit")}, call: recordWrite,
			step: "recording a write",
		},
		"writes pruned from a table that refuses it": {
			before: recordedLongAgo, tamper: []statement{refusing("DELETE", "write_audit")}, call: recordWrite,
			step: "pruning the writes recorded",
		},
		"a write with no repository": {
			before: recordedOnce,
			tamper: []statement{
				dropped("write_audit"),
				table(`CREATE TABLE write_audit (
					id INTEGER PRIMARY KEY, made_at TEXT, repo TEXT, surface TEXT, actor TEXT,
					write_name TEXT, subject TEXT, outcome TEXT
				)`),
				table(`INSERT INTO write_audit (made_at) VALUES ('2026-09-22T12:00:00.000000000Z')`),
			},
			call: writesSince, step: "reading a write recorded",
		},
		"writes whose second row fails as it is read": {
			// SQLite reads a query's first row as the query starts, so the
			// newer write is answered and the older one fails while the read
			// is under way.
			before: recordedOnce,
			tamper: []statement{
				dropped("write_audit"),
				table(`CREATE TABLE audited (made_at TEXT, subject TEXT, number INTEGER)`),
				{
					query: `INSERT INTO audited (made_at, subject, number)
						VALUES ('2026-09-22T12:00:00.000000000Z', 'PROJ-7', 1),
						('2026-09-22T11:00:00.000000000Z', 'PROJ-8', ?)`,
					args: []any{smallestInteger},
				},
				table(`CREATE VIEW write_audit AS SELECT rowid AS id, made_at, 'r' AS repo, 'cli' AS surface,
					'you' AS actor, 'changeStatus' AS write_name, subject,
					CASE WHEN abs(number) > 0 THEN 'done' END AS outcome FROM audited`),
			},
			call: writesSince, step: "reading the writes recorded",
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

func TestAStoreWithNoAuditReadsNoWrites(t *testing.T) {
	t.Parallel()

	cases := map[string]store.Store{
		"switched off":             store.New(t.TempDir(), store.ModeOff),
		"a dry run's with no file": store.New(t.TempDir(), store.ModeWrites).ReadOnly(),
	}

	for name, kept := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			readBack, err := writesSince(t.Context(), kept)

			// Assert
			if err != nil || readBack {
				t.Errorf("WritesSince read back %v, %v; want none, and no error", readBack, err)
			}
		})
	}
}

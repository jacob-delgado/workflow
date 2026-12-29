// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/store"
)

// transitioned is a write the command line made at theTime.
func transitioned() store.AuditEntry {
	return store.AuditEntry{
		At: theTime(), Repo: repo, Surface: "cli", Actor: "you",
		Write: "changeStatus", Subject: "PROJ-7", Outcome: store.AuditDone,
	}
}

// recordWrite records the entry transitioned names.
func recordWrite(ctx context.Context, kept store.Store) (bool, error) {
	return false, kept.RecordWrite(ctx, transitioned())
}

// writesSince reads every write recorded since a day before theTime.
func writesSince(ctx context.Context, kept store.Store) (bool, error) {
	written, err := kept.WritesSince(ctx, theTime().Add(-24*time.Hour))

	return len(written) > 0, err
}

// record records entry in kept, failing the test when it cannot.
func record(t *testing.T, kept store.Store, entry store.AuditEntry) {
	t.Helper()

	err := kept.RecordWrite(t.Context(), entry)
	if err != nil {
		t.Fatalf("RecordWrite(%+v): %v", entry, err)
	}
}

func TestAnAuditEntryIsReadBackAsRecorded(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	record(t, kept, transitioned())

	// Act
	written, err := kept.WritesSince(t.Context(), theTime().Add(-time.Hour))

	// Assert
	if err != nil || !slices.Equal(written, []store.AuditEntry{transitioned()}) {
		t.Errorf("WritesSince = %+v, %v; want the entry recorded, as it was", written, err)
	}
}

func TestEveryOutcomeIsReadBackAsRecorded(t *testing.T) {
	t.Parallel()

	for _, outcome := range []store.AuditOutcome{store.AuditDone, store.AuditFailed, store.AuditRefused} {
		t.Run(string(outcome), func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := store.New(t.TempDir(), store.ModeWrites)
			entry := transitioned()
			entry.Outcome = outcome
			record(t, kept, entry)

			// Act
			written, err := kept.WritesSince(t.Context(), theTime())

			// Assert
			if err != nil || !slices.Equal(written, []store.AuditEntry{entry}) {
				t.Errorf("WritesSince = %+v, %v; want the write recorded as %s", written, err, outcome)
			}
		})
	}
}

func TestWritesAreReadBackNewestFirstFromTheMomentGiven(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	older, newer, before := transitioned(), transitioned(), transitioned()
	older.At, newer.At, before.At = theTime().Add(-time.Hour), theTime(), theTime().Add(-3*time.Hour)
	newer.Subject = "PROJ-8"

	for _, entry := range []store.AuditEntry{older, before, newer} {
		record(t, kept, entry)
	}

	// Act
	written, err := kept.WritesSince(t.Context(), theTime().Add(-2*time.Hour))

	// Assert
	if err != nil || !slices.Equal(written, []store.AuditEntry{newer, older}) {
		t.Errorf("WritesSince = %+v, %v; want the newer, then the older, and none from before", written, err)
	}
}

func TestAnEntryPastRetentionIsPrunedOnTheNextRecord(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	stale, kept89 := transitioned(), transitioned()
	stale.At = theTime().Add(-store.AuditRetention - time.Second)
	kept89.At = theTime().Add(-89 * 24 * time.Hour)

	record(t, kept, stale)
	record(t, kept, kept89)

	// Act
	record(t, kept, transitioned())

	// Assert
	written, err := kept.WritesSince(t.Context(), time.Time{})
	if err != nil || !slices.Equal(written, []store.AuditEntry{transitioned(), kept89}) {
		t.Errorf("WritesSince = %+v, %v; want the entry past 90 days pruned and the rest kept", written, err)
	}
}

func TestCleanAllKeepsTheAuditFile(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	kept := store.New(dir, store.ModeWrites)
	record(t, kept, transitioned())

	// Act
	err := store.Clean(dir, store.CleanAll)

	// Assert
	written, readErr := kept.WritesSince(t.Context(), theTime().Add(-time.Hour))
	if err != nil || readErr != nil || len(written) != 1 {
		t.Errorf("after a clean of everything (%v), the audit reads %+v, %v; want it kept", err, written, readErr)
	}
}

func TestTheAuditFileIsNotListedAmongTheDataToClean(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	record(t, store.New(dir, store.ModeWrites), transitioned())

	// Act
	files, err := store.Files(t.Context(), dir)

	// Assert
	if err != nil || len(files) != 0 {
		t.Errorf("Files = %+v, %v; want the audit file left out, and nothing else there", files, err)
	}
}

func TestAnAuditEntryOfAnUnknownOutcomeIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	entry := transitioned()
	entry.Outcome = "maybe"

	// Act
	err := kept.RecordWrite(t.Context(), entry)

	// Assert
	if !errors.Is(err, store.ErrUnknownOutcome) {
		t.Errorf("RecordWrite = %v, want ErrUnknownOutcome", err)
	}
}

func TestAnAuditRowOfTheWrongShapeIsLeftOut(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	kept := store.New(dir, store.ModeWrites)
	record(t, kept, transitioned())

	for _, tamper := range []string{
		`INSERT INTO write_audit (made_at, repo, surface, actor, write_name, subject, outcome)
			VALUES ('2026-09-22T12:00:00.000000000Z', 'r', 'cli', 'you', 'changeStatus', 'PROJ-9', 'maybe')`,
		`INSERT INTO write_audit (made_at, repo, surface, actor, write_name, subject, outcome)
			VALUES ('2026-09-22T12:00:00.000000000Z', 'r', 'cli', 'you', '', 'PROJ-9', 'done')`,
		`INSERT INTO write_audit (made_at, repo, surface, actor, write_name, subject, outcome)
			VALUES ('9999-not-a-time', 'r', 'cli', 'you', 'changeStatus', 'PROJ-9', 'done')`,
	} {
		execAudit(t, dir, tamper)
	}

	// Act
	written, err := kept.WritesSince(t.Context(), time.Time{})

	// Assert
	if err != nil || !slices.Equal(written, []store.AuditEntry{transitioned()}) {
		t.Errorf("WritesSince = %+v, %v; want the rows of the wrong shape left out", written, err)
	}
}

func TestADisabledOrReadOnlyStoreRecordsNoWrite(t *testing.T) {
	t.Parallel()

	cases := map[string]func(dir string) store.Store{
		"switched off": func(dir string) store.Store { return store.New(dir, store.ModeOff) },
		"a dry run's":  func(dir string) store.Store { return store.New(dir, store.ModeWrites).ReadOnly() },
	}

	for name, open := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := filepath.Join(t.TempDir(), "workflow")

			// Act
			err := open(dir).RecordWrite(t.Context(), transitioned())

			// Assert
			_, statErr := os.Stat(dir)
			if err != nil || !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("RecordWrite = %v and made %s (stat: %v); want nothing recorded and nothing made",
					err, dir, statErr)
			}
		})
	}
}

func TestAReadOnlyStoreReadsTheWritesRecorded(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	record(t, store.New(dir, store.ModeWrites), transitioned())

	// Act
	written, err := store.New(dir, store.ModeWrites).ReadOnly().WritesSince(t.Context(), time.Time{})

	// Assert
	if err != nil || !slices.Equal(written, []store.AuditEntry{transitioned()}) {
		t.Errorf("WritesSince = %+v, %v; want what was recorded, read without writing", written, err)
	}
}

func TestEveryAuditMethodReportsADirectoryItCannotCreate(t *testing.T) {
	t.Parallel()

	for name, call := range auditCalls() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			parent := filepath.Join(t.TempDir(), "not-a-directory")

			err := os.WriteFile(parent, []byte("a file"), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			kept := store.New(filepath.Join(parent, "store"), store.ModeWrites)

			// Act
			readBack, err := call(t.Context(), kept)

			// Assert
			if err == nil || readBack {
				t.Errorf("%s = %v, read back %v; want the directory it could not create reported", name, err, readBack)
			}
		})
	}
}

func TestAnAuditFileThatIsNotADatabaseIsReported(t *testing.T) {
	t.Parallel()

	for name, call := range auditCalls() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()

			err := os.WriteFile(filepath.Join(dir, "audit.db"), []byte("not a database, but long enough to say so"), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			// Act
			readBack, err := call(t.Context(), store.New(dir, store.ModeWrites))

			// Assert
			if err == nil || readBack {
				t.Errorf("%s = %v, read back %v; want the file reported", name, err, readBack)
			}
		})
	}
}

// auditCalls are every method that opens audit.db, by name.
func auditCalls() map[string]storeCall {
	return map[string]storeCall{
		"RecordWrite": recordWrite, "WritesSince": writesSince, "Park": park, "PendingWrites": pendingWrites,
		"Parked": parkedWrite, "Decide": decide,
	}
}

// execAudit runs query on the audit database in dir, as another program
// would.
func execAudit(t *testing.T, dir, query string, args ...any) {
	t.Helper()

	database := openFile(t, filepath.Join(dir, "audit.db"))
	defer func() { _ = database.Close() }()

	_, err := database.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("running %q on the audit database: %v", query, err)
	}
}

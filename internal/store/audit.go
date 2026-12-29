// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jacob-delgado/workflow/internal/tier"
)

// auditName is the audit's file name, beside the cache's and the kept
// data's. It holds a line for each write a surface made, and is neither
// listed nor removed by a clean: a record a clean could erase is no record of
// what an agent did.
const auditName = "audit.db"

// auditSchemaVersion is the version of the schema auditSchema makes, stamped
// into the file as SQLite's user_version. A file at another version is
// discarded whole and made again, as the other files are, losing the writes
// it recorded.
const auditSchemaVersion = 1

// AuditRetention is how long a write is kept: each record prunes every write
// made longer than this before it.
const AuditRetention = 90 * 24 * time.Hour

// ErrUnknownOutcome refuses a write recorded with an outcome the audit does
// not know.
var ErrUnknownOutcome = errors.New("not an outcome the audit records")

// AuditOutcome is how a write recorded went.
type AuditOutcome string

// The outcomes a write is recorded with: done, failed as it ran, or refused
// before it ran.
const (
	AuditDone    AuditOutcome = "done"
	AuditFailed  AuditOutcome = "failed"
	AuditRefused AuditOutcome = "refused"
)

// known reports whether o is an outcome the audit records.
func (o AuditOutcome) known() bool {
	return o == AuditDone || o == AuditFailed || o == AuditRefused
}

// AuditEntry is one write a surface made: when, in which repository by its
// credential-free key, on which surface and for whom, the write by the name
// internal/tier gives it, what it was made to, again by a credential-free
// identifier such as an issue key, and how it went. Its tier is read from
// the write's name, never kept beside it.
type AuditEntry struct {
	At      time.Time
	Repo    string
	Surface string
	Actor   string
	Write   tier.Write
	Subject string
	Outcome AuditOutcome
}

// auditFile is audit.db, the writes made.
func auditFile() storeFile {
	return storeFile{name: auditName, pragmas: dsnPragmas, version: auditSchemaVersion, tables: auditSchema}
}

// auditSchema makes the write audit's table and the parked writes'. Neither
// takes an index: 90 days of one person's writes are read whole in less time
// than an index saves.
func auditSchema() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS write_audit (
			id         INTEGER PRIMARY KEY,
			made_at    TEXT NOT NULL,
			repo       TEXT NOT NULL,
			surface    TEXT NOT NULL,
			actor      TEXT NOT NULL,
			write_name TEXT NOT NULL,
			subject    TEXT NOT NULL,
			outcome    TEXT NOT NULL
		) STRICT`,
		pendingSchema(),
	}
}

// RecordWrite records entry, and prunes every write made longer than
// AuditRetention before it. A disabled or read-only store records nothing.
func (s Store) RecordWrite(ctx context.Context, entry AuditEntry) error {
	if !entry.Outcome.known() {
		return fmt.Errorf("%w: %q", ErrUnknownOutcome, entry.Outcome)
	}

	if s.writesNothing() {
		return nil
	}

	database, err := s.openFile(ctx, auditFile())
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()

	return inTransaction(ctx, database, "recording a write", func(transaction *sql.Tx) error {
		_, err := transaction.ExecContext(ctx,
			`INSERT INTO write_audit (made_at, repo, surface, actor, write_name, subject, outcome)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
			timestamp(entry.At), entry.Repo, entry.Surface, entry.Actor, entry.Write, entry.Subject,
			string(entry.Outcome))
		if err != nil {
			return fmt.Errorf("recording a write: %w", err)
		}

		_, err = transaction.ExecContext(ctx,
			`DELETE FROM write_audit WHERE made_at < ?`, timestamp(entry.At.Add(-AuditRetention)))
		if err != nil {
			return fmt.Errorf("pruning the writes recorded: %w", err)
		}

		return nil
	})
}

// WritesSince is every write recorded from since on, the newest first. A row
// of the wrong shape is left out. A disabled store, or one with none,
// reports none.
func (s Store) WritesSince(ctx context.Context, since time.Time) ([]AuditEntry, error) {
	database, found, err := s.readFile(ctx, auditFile())
	if err != nil || !found {
		return nil, err
	}
	defer func() { _ = database.Close() }()

	rows, err := database.QueryContext(ctx,
		`SELECT made_at, repo, surface, actor, write_name, subject, outcome FROM write_audit
			WHERE made_at >= ? ORDER BY made_at DESC, id DESC`, timestamp(since))
	if err != nil {
		return nil, fmt.Errorf("reading the writes recorded: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var written []AuditEntry

	for rows.Next() {
		entry, ok, err := scanAuditEntry(rows)
		if err != nil {
			return nil, err
		}

		if ok {
			written = append(written, entry)
		}
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("reading the writes recorded: %w", err)
	}

	return written, nil
}

// scanAuditEntry reads one row, and whether it is the shape RecordWrite
// writes: a time that reads back, a write named, an outcome known.
func scanAuditEntry(rows *sql.Rows) (AuditEntry, bool, error) {
	var (
		entry   AuditEntry
		madeAt  string
		outcome string
	)

	err := rows.Scan(&madeAt, &entry.Repo, &entry.Surface, &entry.Actor, &entry.Write, &entry.Subject, &outcome)
	if err != nil {
		return AuditEntry{}, false, fmt.Errorf("reading a write recorded: %w", err)
	}

	at, readable := addedAt(madeAt)
	entry.At, entry.Outcome = at, AuditOutcome(outcome)

	return entry, readable && entry.Write != "" && entry.Outcome.known(), nil
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jacob-delgado/workflow/internal/tier"
)

// ApprovalLife is how long a parked write waits for its approver: one not
// decided by then can no longer be approved, and is left to read as expired.
const ApprovalLife = time.Hour

var (
	// ErrNothingParks refuses to park a write in a store that keeps
	// nothing, switched off or a dry run's: a write no one could approve is
	// refused rather than parked.
	ErrNothingParks = errors.New("the store keeps nothing here, so no write can wait for approval")
	// ErrNoPendingWrite is an approval of a write no one parked by that id.
	ErrNoPendingWrite = errors.New("no write waits for approval by that id")
	// ErrApprovalExpired is an approval of a write that waited past
	// ApprovalLife.
	ErrApprovalExpired = errors.New("the write waited past its hour, so it can no longer be approved")
	// ErrDecidedAlready is an approval of a write already approved or
	// rejected, here or by another approver.
	ErrDecidedAlready = errors.New("the write was approved or rejected already")
	// ErrApprovalChanged is an approval of a write that reads differently
	// now from what its approver was shown.
	ErrApprovalChanged = errors.New("the write reads differently from what was shown, so it was not approved")
	// ErrUnknownDecision is a decision other than an approval or a rejection.
	ErrUnknownDecision = errors.New("a write is approved or rejected")
)

// Decision is where a parked write stands.
type Decision string

// The decisions a parked write takes: waiting for its approver, approved, or
// rejected.
const (
	Waiting  Decision = "waiting"
	Approved Decision = "approved"
	Rejected Decision = "rejected"
)

// Expired is where a write stands that waited past ApprovalLife undecided:
// the store keeps it waiting, and StandsAt reads it so.
const Expired Decision = "expired"

// known reports whether d is a decision the store keeps.
func (d Decision) known() bool {
	return d == Waiting || d == Approved || d == Rejected
}

// PendingWrite is a write an agent asked for past what it was granted,
// parked until its owner approves or rejects it: when, in which repository
// by its credential-free key, on which surface and by whom, the write by the
// name internal/tier gives it, and everything it would do — the channel and
// the whole text a post sends, the way it goes (Via), the pull request, the
// head it must still be at, the announcement's moment, whether it waits for
// CI to pass at that head (WhenCIPasses) and the merge's method, each empty
// where the write has none. None is a credential: a write that carries one
// is never parked.
type PendingWrite struct {
	ID       string
	ParkedAt time.Time
	Repo     string
	Surface  string
	Actor    string
	Write    tier.Write
	Channel  string
	Text     string
	// Via is the messaging service a post goes to and how it posts there,
	// as the configuration said when it was parked, which an approval runs
	// it only by; empty for a merge.
	Via          string
	Pull         int
	Head         string
	Moment       string
	WhenCIPasses bool
	Method       string
	Decision     Decision
	DecidedAt    time.Time
}

// Expires is when the write can no longer be approved.
func (p PendingWrite) Expires() time.Time {
	return p.ParkedAt.Add(ApprovalLife)
}

// StandsAt is where the write stands at now: its decision, or Expired for
// one still waiting once its hour is up.
func (p PendingWrite) StandsAt(now time.Time) Decision {
	if p.Decision == Waiting && !now.Before(p.Expires()) {
		return Expired
	}

	return p.Decision
}

// Digest is a hash of everything the write would do, and which write it is:
// what its approver is shown and approves, read again from the store when
// the approval is claimed, so a write that changed meanwhile is not run. Each
// field is length-prefixed, so no two writes' fields run together alike.
func (p PendingWrite) Digest() string {
	hash := sha256.New()

	for _, field := range []string{
		p.ID, p.Repo, string(p.Write), p.Channel, p.Text, p.Via, strconv.Itoa(p.Pull), p.Head, p.Moment,
		strconv.FormatBool(p.WhenCIPasses), p.Method,
	} {
		_ = binary.Write(hash, binary.BigEndian, uint64(len(field)))
		_, _ = hash.Write([]byte(field))
	}

	return hex.EncodeToString(hash.Sum(nil))
}

// Approval is a decision on one parked write: its id, the digest of what
// its approver was shown, needed to approve and not to reject, the decision
// and when it was made.
type Approval struct {
	ID       string
	Digest   string
	Decision Decision
	At       time.Time
}

// pendingSchema makes the parked writes' table, in audit.db beside the
// writes made, since an approval is part of that record.
func pendingSchema() string {
	return `CREATE TABLE IF NOT EXISTS pending_write (
		id         TEXT PRIMARY KEY,
		parked_at  TEXT NOT NULL,
		repo       TEXT NOT NULL,
		surface    TEXT NOT NULL,
		actor      TEXT NOT NULL,
		write_name TEXT NOT NULL,
		channel    TEXT NOT NULL,
		text       TEXT NOT NULL,
		via        TEXT NOT NULL,
		pull       INTEGER NOT NULL,
		head       TEXT NOT NULL,
		moment     TEXT NOT NULL,
		when_ci_passes INTEGER NOT NULL,
		method     TEXT NOT NULL,
		decision   TEXT NOT NULL,
		decided_at TEXT
	) STRICT`
}

// pendingIDLength is how many of rand.Text's characters a parked write's id
// takes: enough that two never meet, few enough to type.
const pendingIDLength = 10

// Park keeps write waiting for its approver, under an id of its own, and
// answers it as kept; each park prunes the parked writes older than
// AuditRetention. A store that keeps nothing parks nothing: ErrNothingParks.
func (s Store) Park(ctx context.Context, write PendingWrite) (PendingWrite, error) {
	if s.writesNothing() {
		return PendingWrite{}, ErrNothingParks
	}

	database, err := s.openFile(ctx, auditFile())
	if err != nil {
		return PendingWrite{}, err
	}
	defer func() { _ = database.Close() }()

	write.ID, write.Decision, write.DecidedAt = rand.Text()[:pendingIDLength], Waiting, time.Time{}

	err = inTransaction(ctx, database, "parking a write", func(transaction *sql.Tx) error {
		_, err := transaction.ExecContext(ctx,
			`INSERT INTO pending_write (id, parked_at, repo, surface, actor, write_name, channel, text, via, pull,
				head, moment, when_ci_passes, method, decision, decided_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			write.ID, timestamp(write.ParkedAt), write.Repo, write.Surface, write.Actor, write.Write,
			write.Channel, write.Text, write.Via, write.Pull, write.Head, write.Moment, write.WhenCIPasses,
			write.Method, string(Waiting))
		if err != nil {
			return fmt.Errorf("parking a write: %w", err)
		}

		_, err = transaction.ExecContext(ctx,
			`DELETE FROM pending_write WHERE parked_at < ?`, timestamp(write.ParkedAt.Add(-AuditRetention)))
		if err != nil {
			return fmt.Errorf("pruning the parked writes: %w", err)
		}

		return nil
	})
	if err != nil {
		return PendingWrite{}, err
	}

	return write, nil
}

// pendingColumns are a parked write's columns, in the order scanPending
// reads them.
const pendingColumns = `id, parked_at, repo, surface, actor, write_name, channel, text, via, pull, head, moment,
	when_ci_passes, method, decision, decided_at`

// PendingWrites is every write still waiting at now, in every repository,
// the oldest first: neither decided nor expired. A row of the wrong shape is
// left out. A store with none reports none.
func (s Store) PendingWrites(ctx context.Context, now time.Time) ([]PendingWrite, error) {
	database, found, err := s.readFile(ctx, auditFile())
	if err != nil || !found {
		return nil, err
	}
	defer func() { _ = database.Close() }()

	rows, err := database.QueryContext(ctx,
		`SELECT `+pendingColumns+` FROM pending_write WHERE decision = ? AND parked_at > ? ORDER BY parked_at, id`,
		string(Waiting), timestamp(now.Add(-ApprovalLife)))
	if err != nil {
		return nil, fmt.Errorf("reading the parked writes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var waiting []PendingWrite

	for rows.Next() {
		write, ok, err := scanPending(rows)
		if err != nil {
			return nil, err
		}

		if ok {
			waiting = append(waiting, write)
		}
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("reading the parked writes: %w", err)
	}

	return waiting, nil
}

// Parked is the write parked by writeID, however it stands, and whether
// there is one of the shape Park keeps.
func (s Store) Parked(ctx context.Context, writeID string) (PendingWrite, bool, error) {
	database, found, err := s.readFile(ctx, auditFile())
	if err != nil || !found {
		return PendingWrite{}, false, err
	}
	defer func() { _ = database.Close() }()

	return parkedIn(ctx, database, writeID)
}

// parkedIn is the write parked by id in database, and whether there is one
// of the shape Park keeps.
func parkedIn(ctx context.Context, database *sql.DB, id string) (PendingWrite, bool, error) {
	rows, err := database.QueryContext(ctx, `SELECT `+pendingColumns+` FROM pending_write WHERE id = ?`, id)
	if err != nil {
		return PendingWrite{}, false, fmt.Errorf("reading a parked write: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		err = rows.Err()
		if err != nil {
			return PendingWrite{}, false, fmt.Errorf("reading a parked write: %w", err)
		}

		return PendingWrite{}, false, nil
	}

	return scanPending(rows)
}

// scanPending reads one parked write, and whether it is the shape Park
// keeps: an id, a time that reads back, a write named, a decision known, and
// a decision's time that reads back where there is one.
func scanPending(rows *sql.Rows) (PendingWrite, bool, error) {
	var (
		write     PendingWrite
		parkedAt  string
		decision  string
		decidedAt sql.NullString
	)

	err := rows.Scan(&write.ID, &parkedAt, &write.Repo, &write.Surface, &write.Actor, &write.Write,
		&write.Channel, &write.Text, &write.Via, &write.Pull, &write.Head, &write.Moment, &write.WhenCIPasses,
		&write.Method, &decision, &decidedAt)
	if err != nil {
		return PendingWrite{}, false, fmt.Errorf("reading a parked write: %w", err)
	}

	at, readable := addedAt(parkedAt)
	write.ParkedAt, write.Decision = at, Decision(decision)

	decidedReadable := true
	if decidedAt.Valid {
		write.DecidedAt, decidedReadable = addedAt(decidedAt.String)
	}

	return write, readable && decidedReadable && write.ID != "" && write.Write != "" && write.Decision.known(), nil
}

// Decide approves or rejects the write approval names, once, of every
// approver asking at once: one statement takes it from waiting, so one
// decides it and each other is ErrDecidedAlready. A write no one parked by
// that id is ErrNoPendingWrite, one past its hour ErrApprovalExpired, and an
// approval whose digest is not the write's as it reads now
// ErrApprovalChanged, each deciding nothing. It answers the write decided.
func (s Store) Decide(ctx context.Context, approval Approval) (PendingWrite, error) {
	if approval.Decision != Approved && approval.Decision != Rejected {
		return PendingWrite{}, fmt.Errorf("%w, not %q", ErrUnknownDecision, approval.Decision)
	}

	if s.writesNothing() {
		return PendingWrite{}, ErrNothingParks
	}

	database, err := s.openFile(ctx, auditFile())
	if err != nil {
		return PendingWrite{}, err
	}
	defer func() { _ = database.Close() }()

	write, found, err := parkedIn(ctx, database, approval.ID)
	if err != nil {
		return PendingWrite{}, err
	}

	err = refusedDecision(write, found, approval)
	if err != nil {
		return PendingWrite{}, err
	}

	err = decideIn(ctx, database, approval)
	if err != nil {
		return PendingWrite{}, err
	}

	write.Decision, write.DecidedAt = approval.Decision, approval.At.UTC()

	return write, nil
}

// refusedDecision is why approval cannot decide write, found by its id, if
// it cannot.
func refusedDecision(write PendingWrite, found bool, approval Approval) error {
	switch {
	case !found:
		return ErrNoPendingWrite
	case write.Decision != Waiting:
		return ErrDecidedAlready
	case !approval.At.Before(write.Expires()):
		return ErrApprovalExpired
	case approval.Decision == Approved && approval.Digest != write.Digest():
		return ErrApprovalChanged
	default:
		return nil
	}
}

// decideIn takes the write approval names from waiting to its decision in
// database, in one statement, or reports ErrDecidedAlready where another
// approver took it first.
func decideIn(ctx context.Context, database *sql.DB, approval Approval) error {
	result, err := database.ExecContext(ctx,
		`UPDATE pending_write SET decision = ?, decided_at = ? WHERE id = ? AND decision = ?`,
		string(approval.Decision), timestamp(approval.At), approval.ID, string(Waiting))
	if err != nil {
		return fmt.Errorf("deciding a parked write: %w", err)
	}

	decided, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("deciding a parked write: %w", err)
	}

	if decided == 0 {
		return ErrDecidedAlready
	}

	return nil
}

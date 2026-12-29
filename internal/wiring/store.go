// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// ReadOnlyStore is the store's seams for a dry run: they read what an earlier
// session kept, when the store is already on disk, and never create or write
// it. A dry run posts nothing, so it claims nothing either.
func (e Environment) ReadOnlyStore(cfg config.Config, where Workspace) seams.Store {
	bound := storeDeps(e.onDisk(cfg).ReadOnly(), cfg, where)
	bound.ClaimAnnounce, bound.ConfirmAnnounce, bound.ReleaseAnnounce, bound.ReclaimAnnounce = nil, nil, nil, nil

	return bound
}

// onDisk is the store in the environment's state directory, as the
// configuration keeps it or disables it.
func (e Environment) onDisk(cfg config.Config) store.Store {
	dir, _ := e.StateDir()

	if cfg.Store.Disabled {
		return store.New(dir, store.ModeOff)
	}

	return store.New(dir, store.ModeWrites)
}

// storeDeps binds the on-disk store to this repository, so the interface can open
// on what was done here before. A store with nowhere to keep its file, or one the
// configuration disabled, no-ops through the same seams, so the interface simply
// learns nothing.
func storeDeps(kept store.Store, cfg config.Config, where Workspace) seams.Store {
	repo := repoKey(where)
	instance := instanceKey(cfg.Jira.BaseURL)
	claims := announceClaims{kept: kept, repo: repo}

	return bindKept(kept, where, seams.Store{
		LastScope: func(ctx context.Context) (string, bool) {
			scope, found, _ := kept.LastScope(ctx, repo)

			// The store is a file on disk: what it reads back is untrusted, so
			// neutralize any terminal control it may carry before the composer shows it.
			return sanitize.Line(scope), found
		},
		RecordScope: func(ctx context.Context, scope string) error {
			return kept.RecordScope(ctx, repo, sanitize.Line(scope), time.Now())
		},
		Announced:       claims.announced,
		ClaimAnnounce:   claims.claim,
		ConfirmAnnounce: claims.confirm,
		ReleaseAnnounce: claims.release,
		ReclaimAnnounce: claims.reclaim,
		CachedIssues: func(ctx context.Context, view string) ([]jira.Issue, bool) {
			cached, found, _ := kept.CachedIssues(ctx, instance, view)
			if !found {
				return nil, false
			}

			return cacheableRows(fromCachedIssues(cached))
		},
		CacheIssues: func(ctx context.Context, view string, issues []jira.Issue, readAt time.Time) error {
			rows, keep := cacheableRows(issues)
			if !keep {
				return nil
			}

			return kept.CacheIssues(ctx, instance, view, toCachedIssues(rows), readAt)
		},
		RecordWrite: func(ctx context.Context, made seams.Written) error {
			return kept.RecordWrite(ctx, auditEntry(repo, made, time.Now()))
		},
		Parking: parkingIn(kept, repo),
	})
}

// parkingIn is the writes parked in the repository keyed repo, in kept, each
// stamped with the time it is parked or decided at. What is parked is
// neutralized as it goes in, since an agent wrote it, so what an approver is
// shown, what its digest covers and what runs are one text; and again as it
// is read back, since the store is never trusted, so a row planted in it
// with a control reaches no surface as stored, and an approval of what was
// shown of it is refused, its digest not the stored row's.
func parkingIn(kept store.Store, repo string) seams.Parking {
	return seams.Parking{
		Repo: repo,
		Park: func(ctx context.Context, write store.PendingWrite) (store.PendingWrite, error) {
			// Text keeps tag and zero-width characters, which its approver
			// sees nothing of and the post would carry all the same, so a
			// text holding any is refused rather than parked. It refuses a
			// regional flag spelled with tag characters in an agent's post
			// too: a cost taken on purpose, since one written by hand posts
			// as the owner's.
			if sanitize.AsSeen(write.Text) != sanitize.Text(write.Text) {
				return store.PendingWrite{}, seams.ErrUnseenText
			}

			write.Repo, write.ParkedAt = repo, time.Now()

			parked, err := kept.Park(ctx, neutralized(write))

			return neutralized(parked), err
		},
		Waiting: func(ctx context.Context) ([]store.PendingWrite, error) {
			waiting, err := kept.PendingWrites(ctx, time.Now())
			waiting = slices.DeleteFunc(waiting, func(write store.PendingWrite) bool { return write.Repo != repo })

			for index, write := range waiting {
				waiting[index] = neutralized(write)
			}

			return waiting, err
		},
		Parked: func(ctx context.Context, id string) (store.PendingWrite, bool, error) {
			parked, found, err := kept.Parked(ctx, id)

			return neutralized(parked), found, err
		},
		Decide: func(ctx context.Context, approval store.Approval) (store.PendingWrite, error) {
			approval.At = time.Now()

			decided, err := kept.Decide(ctx, approval)

			return neutralized(decided), err
		},
	}
}

// neutralized is write with every text it carries neutralized, as each
// surface shows it.
func neutralized(write store.PendingWrite) store.PendingWrite {
	write.ID, write.Surface, write.Actor, write.Write = sanitize.Line(write.ID), sanitize.Line(write.Surface),
		sanitize.Line(write.Actor), tier.Write(sanitize.Line(string(write.Write)))
	write.Channel, write.Text, write.Via = sanitize.Line(write.Channel), sanitize.Text(write.Text),
		sanitize.Line(write.Via)
	write.Head, write.Moment, write.Method = sanitize.Line(write.Head), sanitize.Line(write.Moment),
		sanitize.Line(write.Method)

	return write
}

// auditEntry is made, a write made in the repository keyed repo at now, as
// the audit keeps it: its text neutralized on the way in, since what it names
// was typed by someone, or read from the tracker or the forge.
func auditEntry(repo string, made seams.Written, now time.Time) store.AuditEntry {
	return store.AuditEntry{
		At: now, Repo: repo, Surface: string(made.Surface), Actor: sanitize.Line(made.Actor),
		Write: made.Write, Subject: sanitize.Line(made.Subject), Outcome: store.AuditOutcome(made.Outcome),
	}
}

// announceClaims are the store's claims on announcements in one repository,
// keyed by repo, its credential-free key.
type announceClaims struct {
	kept store.Store
	repo string
}

// announced is every announcement claimed in the repository at a moment this
// build knows, or why the store could not be read.
func (c announceClaims) announced(ctx context.Context) ([]loop.AnnounceRecord, error) {
	recorded, err := c.kept.Announces(ctx, c.repo)
	if err != nil {
		return nil, fmt.Errorf("reading what was announced: %w", err)
	}

	return knownAnnouncements(recorded), nil
}

// claim claims made before it is posted.
func (c announceClaims) claim(ctx context.Context, made loop.Announced) (loop.Claim, error) {
	claim, err := c.kept.ClaimAnnounce(ctx, c.repo, storedAnnounce(made), time.Now())

	return claimOf(claim), err
}

// confirm records that made's post, claimed at generation, went out.
func (c announceClaims) confirm(ctx context.Context, made loop.Announced, generation int) error {
	return c.kept.ConfirmAnnounce(ctx, c.repo, storedAnnounce(made), generation, time.Now())
}

// release gives up made's first claim, at generation, whose post surely did
// not go out.
func (c announceClaims) release(ctx context.Context, made loop.Announced, generation int) error {
	return c.kept.ReleaseAnnounce(ctx, c.repo, storedAnnounce(made), generation)
}

// reclaim claims made again, from generation seen.
func (c announceClaims) reclaim(ctx context.Context, made loop.Announced, seen int) (loop.Claim, error) {
	claim, err := c.kept.ReclaimAnnounce(ctx, c.repo, storedAnnounce(made), seen, time.Now())

	return claimOf(claim), err
}

// storedAnnounce is made as the store keys it: the moment an opaque number.
func storedAnnounce(made loop.Announced) store.Announce {
	return store.Announce{Pull: made.Pull, Moment: int(made.Moment)}
}

// claimOf is the store's claim as the loop reads it.
func claimOf(claim store.Claim) loop.Claim {
	// A map, not a switch, so there is no last-case arm gobco can never see;
	// a kind the map does not hold reads as the loop's zero, a claim of no
	// kind, which Deliver refuses as not claimed.
	kinds := map[store.ClaimKind]loop.ClaimKind{
		store.ClaimHeld:    loop.ClaimHeld,
		store.ClaimTaken:   loop.ClaimTaken,
		store.ClaimNotKept: loop.ClaimNotKept,
		store.ClaimGone:    loop.ClaimGone,
	}

	return loop.Claim{
		Kind: kinds[claim.Kind], Generation: claim.Generation, ClaimedAt: claim.ClaimedAt, Posted: claim.Posted,
	}
}

// knownAnnouncements are the announcements claimed at a moment this build
// knows, posted or begun and never confirmed. The store is a file on disk, and
// a row it holds at any other moment stands for no announcement this build
// could make, so it is dropped.
func knownAnnouncements(recorded []store.AnnounceRecord) []loop.AnnounceRecord {
	made := make([]loop.AnnounceRecord, 0, len(recorded))

	for _, record := range recorded {
		moment, known := knownMoment(record.Moment)
		if known {
			made = append(made, loop.AnnounceRecord{
				Made:       loop.Announced{Pull: record.Pull, Moment: moment},
				Generation: record.Generation, ClaimedAt: record.ClaimedAt, Posted: record.Posted,
			})
		}
	}

	return made
}

// knownMoment is the moment a stored one stands for, and whether this build
// knows it.
func knownMoment(stored int) (messaging.Moment, bool) {
	moment := messaging.Moment(stored)

	switch moment {
	case messaging.MomentReady, messaging.MomentMerged:
		return moment, true
	}

	return 0, false
}

// instanceKey identifies a Jira instance for the store without keeping its URL:
// a hash of the base URL, empty when none is configured.
func instanceKey(baseURL string) string {
	if baseURL == "" {
		return ""
	}

	sum := sha256.Sum256([]byte(baseURL))

	return hex.EncodeToString(sum[:])
}

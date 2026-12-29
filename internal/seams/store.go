// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package seams

import (
	"context"
	"time"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
)

// Store is what a surface asks of the on-disk store, bound to this repository.
// The wiring binds every cache function, and a disabled store, or one with
// nowhere to keep its file, no-ops through them; it binds the kept seams only
// where the store keeps something, as OwnerLinks says. A command's --dry-run
// binds a store that reads what is already on disk and writes nothing. A nil
// function means the surface was given no such seam, and it simply learns
// nothing from it: under a dry run the terminal is given only the kept reads,
// and --web, handed every bound function, reads nothing from the cache and
// reads kept.db read-only.
type Store struct {
	// LastScope is the commit scope last used in this repository, if one was, so
	// the composer can open on it.
	LastScope func(ctx context.Context) (string, bool)
	// RecordScope remembers the commit scope just used in this repository,
	// and says why it could not.
	RecordScope func(ctx context.Context, scope string) error
	// Announced is every announcement claimed in this repository, by any
	// session, posted or begun and never confirmed, so a surface knows what
	// has already been posted; and why it could not be read.
	Announced func(ctx context.Context) ([]loop.AnnounceRecord, error)
	// ClaimAnnounce claims an announcement before it is posted, so of every
	// session and process asking at once one posts it.
	ClaimAnnounce func(ctx context.Context, made loop.Announced) (loop.Claim, error)
	// ConfirmAnnounce records that the post claimed at a generation went out.
	ConfirmAnnounce func(ctx context.Context, made loop.Announced, generation int) error
	// ReleaseAnnounce gives up a first claim whose post surely did not go out.
	ReleaseAnnounce func(ctx context.Context, made loop.Announced, generation int) error
	// ReclaimAnnounce claims an announcement again, for a post asked for
	// again, only from the generation seen.
	ReclaimAnnounce func(ctx context.Context, made loop.Announced, seen int) (loop.Claim, error)
	// CachedIssues is the issue list last seen for a view, so it can be shown at
	// once before the tracker answers.
	CachedIssues func(ctx context.Context, view string) ([]jira.Issue, bool)
	// CacheIssues remembers the issue list for a view as it was read at
	// readAt, unless a list read later is kept already, and says why it
	// could not.
	CacheIssues func(ctx context.Context, view string, issues []jira.Issue, readAt time.Time) error
	// OwnerLinks is every forge owner decided on this repository's forge host
	// as a Slack workspace, Messaging.Workspace, sees them: whom each is on
	// Slack there, or that they are not on Slack there. An owner decided only
	// in other workspaces is left out, so they are asked again. Kept data
	// survives the cache's schema changes; a file at another kept schema
	// version reads as none. The kept seams, OwnerLinks through RecordGroups,
	// are nil when the store keeps nothing, and the owner ones when there is
	// no forge host to key them by. Each refuses an empty workspace with
	// store.ErrNoWorkspace.
	OwnerLinks func(ctx context.Context, workspace string) ([]loop.OwnerLink, error)
	// LinkOwner records what was decided for a forge owner on this forge
	// host, and whether they are a person or a team: whom they are on Slack
	// in a workspace — a user for a person, a user group for a team — or that
	// they are not on Slack there, so they are not asked again there.
	LinkOwner func(ctx context.Context, workspace string, decision loop.OwnerLink) error
	// ForgetOwner drops what was decided for a forge owner in a workspace, so
	// they are asked again there.
	ForgetOwner func(ctx context.Context, workspace, owner string) error
	// RepoGroups is the user groups of a workspace this repository may tag.
	RepoGroups func(ctx context.Context, workspace string) ([]loop.SlackTarget, error)
	// SetRepoGroups replaces the user groups of a workspace this repository
	// may tag.
	SetRepoGroups func(ctx context.Context, workspace string, groups []loop.SlackTarget) error
	// LastGroups is the groups of a workspace last chosen for this
	// repository's announcement, or that none was chosen there yet.
	LastGroups func(ctx context.Context, workspace string) loop.GroupChoice
	// RecordGroups remembers the groups of a workspace just chosen; one not
	// among RepoGroups, such as a group linked to an owning team, is left out
	// of the choice.
	RecordGroups func(ctx context.Context, workspace string, ids []string) error
	// Favorites is the directories you marked, by path. It, Favor and Unfavor
	// are nil when the store keeps nothing; a dry run keeps Favorites alone.
	Favorites func(ctx context.Context) ([]string, error)
	// Favor marks a directory, an absolute path, a favorite.
	Favor func(ctx context.Context, dir string) error
	// Unfavor forgets a directory as a favorite.
	Unfavor func(ctx context.Context, dir string) error
	// RecordWrite records a write made here in the audit, once it returned;
	// a store that keeps nothing, or a dry run's, records nothing.
	RecordWrite func(ctx context.Context, made Written) error
	// Parking is where a write an agent asked for past what it was granted
	// waits for its owner, in this repository; a store that keeps nothing,
	// or a dry run's, parks nothing.
	Parking Parking
}

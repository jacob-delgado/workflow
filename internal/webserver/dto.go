// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// orZero dereferences an optional field, or returns its zero value when absent.
func orZero[T any](pointer *T) T {
	if pointer == nil {
		var zero T

		return zero
	}

	return *pointer
}

// branchListing is the branches a frame lists: each name, the local ones
// first; which of them only the remote has; and which issues are yours — nil
// counting every issue, as when there is no tracker to ask.
type branchListing struct {
	names  []string
	remote map[string]bool
	mine   map[jira.Key]bool
	// links are the branches linked to an issue by hand, by name.
	links map[string]string
	// worktrees are the other worktrees, by the branch each has checked
	// out, and home what their directories are written from.
	worktrees map[string]gitrepo.Worktree
	home      string
	// stages are the stages each branch's issue has.
	stages branchStages
}

// branchStages is the loop's stages a listed branch's issue has: the
// checked-out branch's, and those of a branch not checked out.
type branchStages struct {
	checkedOut []api.Stage
	elsewhere  []api.Stage
}

// taskBranchesDTO maps branch names to the issues they are named for, keeping
// only the branches that name one of yours and the checked-out branch, whoever
// its issue is assigned to — the work story reads the issue being worked on
// from it — marking the checked-out branch, giving each its issue's stages,
// and saying of each whether only the remote has it and which other worktree
// has it checked out — false and empty too, as the client's schema defaults
// them, so a frame reads back as it was sent. The slice is non-nil so the
// wire value is an empty array rather than null, matching the snapshot's
// other collections.
func taskBranchesDTO(listing branchListing, current, project string) []api.TaskBranch {
	branches := make([]api.TaskBranch, 0, len(listing.names))
	for _, name := range listing.names {
		key, named := loop.NamedIssue(name, listing.links, project)
		if !named || (name != current && listing.mine != nil && !listing.mine[jira.Key(key.Key)]) {
			continue
		}

		remote, worktree := listing.remote[name], listing.worktrees[name]

		shown := ""
		if worktree.Dir != "" {
			shown = workdirs.Shown(worktree.Dir, listing.home)
		}

		checkedOut := name == current

		stages := listing.stages.elsewhere
		if checkedOut {
			stages = listing.stages.checkedOut
		}

		branches = append(branches, api.TaskBranch{
			Name:            name,
			IssueKey:        key.Key,
			Current:         checkedOut,
			Stages:          stages,
			Remote:          &remote,
			Worktree:        &worktree.Dir,
			WorktreeShown:   &shown,
			WorktreeMissing: &worktree.Missing,
		})
	}

	return branches
}

// changesDTO maps the working tree's changes, each with a display-ready kind.
func changesDTO(changes []gitrepo.Change) api.ChangeList {
	out := make([]api.Change, 0, len(changes))
	for _, change := range changes {
		out = append(out, api.Change{
			Path:         change.Path,
			OriginalPath: report.Optional(change.OriginalPath),
			Kind:         api.ChangeKind(change.Kind()),
			Staged:       change.IsStaged(),
			HasUnstaged:  change.HasUnstaged(),
			Conflicted:   change.Conflicted(),
		})
	}

	return api.ChangeList{Changes: out}
}

// messagingDTO maps the messaging destination: the service in use, the channel
// a post naming none goes to, none through a webhook, its alternates (an empty
// list rather than null on the wire), and who a post would come from.
func messagingDTO(cfg config.Config, author string) api.MessagingDestination {
	channels := cfg.Messaging.ChannelChoices()
	if channels == nil {
		channels = []string{}
	}

	return api.MessagingDestination{
		Kind:       messagingKind(cfg.Messaging.Kind),
		Service:    cfg.Messaging.Service(),
		Configured: cfg.Messaging.Mode() != config.MessagingNone,
		Channel:    loop.DefaultChannel(cfg.Messaging),
		Channels:   channels,
		Author:     author,
	}
}

// messagingKind maps the service a messaging block posts to onto its wire
// word. A map, so exhaustive keeps it complete; the empty kind is read as
// Slack, as the configuration reads it.
func messagingKind(kind config.MessagingKind) api.MessagingDestinationKind {
	return map[config.MessagingKind]api.MessagingDestinationKind{
		"":                 api.MessagingDestinationKindSlack,
		config.KindSlack:   api.MessagingDestinationKindSlack,
		config.KindTeams:   api.MessagingDestinationKindTeams,
		config.KindDiscord: api.MessagingDestinationKindDiscord,
		config.KindWebhook: api.MessagingDestinationKindWebhook,
	}[kind]
}

// linkedIssue is the issue branch and its pull request are for, wherever it
// was named, with its page; nil when none is. Its key and page are worked out
// here, never read from the tracker, since the stream reads the review often.
func (s *server) linkedIssue(branch gitrepo.Branch, pull forge.PullRequest) *api.LinkedIssue {
	ref, origin, found := loop.BranchIssue(loop.IssueSource{
		Branch: branch.Name, Link: branch.IssueLink, Pull: &pull, Project: s.config().Jira.Project,
	})
	if !found {
		return nil
	}

	origins := map[loop.IssueOrigin]api.LinkedIssueOrigin{
		loop.OriginLink: api.LinkedIssueOriginByHand, loop.OriginBranch: api.LinkedIssueOriginBranchName,
		loop.OriginPull: api.LinkedIssueOriginPullRequest,
	}

	return &api.LinkedIssue{
		Key: ref.Key, Tracker: report.TrackerOf(jira.Key(ref.Key)), URL: s.browseURL(jira.Key(ref.Key)),
		Origin: origins[origin],
	}
}

// credentialsDTO is where credentials are kept here, each source a keychain
// leaves ignored in the configuration in effect and everyone besides its
// services who can see a credential, each file written from your home.
func (s *server) credentialsDTO() api.Credentials {
	places := s.deps.Repositories
	ignoredNow, onlookersNow := s.credentialsInEffect()

	ignored := make([]api.IgnoredCredential, 0, len(ignoredNow))
	for _, source := range ignoredNow {
		ignored = append(ignored, ignoredCredentialDTO(source, places.Here.Config, places.Home))
	}

	onlookers := make([]api.Onlooker, 0, len(onlookersNow))
	for _, onlooker := range onlookersNow {
		onlookers = append(onlookers, onlookerDTO(onlooker, places.Here.Config, places.Home))
	}

	return api.Credentials{Store: storeShown(s.deps.Credentials), Ignored: ignored, Onlookers: onlookers}
}

// credentialsInEffect is every source a keychain leaves unread in the
// configuration in effect, and everyone besides its services who can see a
// credential.
func (s *server) credentialsInEffect() (credentials.Ignored, credentials.Onlookers) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.ignored, s.onlookers
}

// storeShown is store as the API spells it, or nil for one no one has looked
// for, credentialStoreDTO's one refusal, which a frame shows as no store.
func storeShown(store config.CredentialStore) *api.CredentialStore {
	spelled, err := credentialStoreDTO(store)
	if err != nil {
		return nil
	}

	return &spelled
}

// ignoredCredentialDTO is source as the API gives it: where it is, its file
// written from home where it is one, its key or variable, and what to do
// about it.
func ignoredCredentialDTO(source credentials.IgnoredSource, path, home string) api.IgnoredCredential {
	return api.IgnoredCredential{
		Where: api.IgnoredCredentialWhere(source.Where.Spelled()),
		File:  report.Optional(source.Where.File(path, home)),
		What:  source.What,
		Fix:   source.Fix(),
	}
}

// onlookerDTO is onlooker as the API gives it: how it watches, where it is
// set, its file written from home where it is one, what sets it, what it is
// at where it is at something, what it sees and what to do about it.
func onlookerDTO(onlooker credentials.Onlooker, path, home string) api.Onlooker {
	return api.Onlooker{
		Watch: api.OnlookerWatch(onlooker.Watch.Spelled()),
		Where: api.OnlookerWhere(onlooker.Where.Spelled()),
		File:  report.Optional(onlooker.Where.File(path, home)),
		What:  onlooker.What,
		At:    report.Optional(onlooker.At),
		Seen:  onlooker.Seen(path, home),
		Fix:   onlooker.Fix(),
	}
}

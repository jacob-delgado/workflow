// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"slices"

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

// optional carries an empty string to the wire as an absent field rather than an
// empty one, for the properties the contract marks optional.
func optional(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

// orZero dereferences an optional field, or returns its zero value when absent.
func orZero[T any](pointer *T) T {
	if pointer == nil {
		var zero T

		return zero
	}

	return *pointer
}

// branchDTO maps the current branch and its commits.
func branchDTO(branch gitrepo.Branch) api.Branch {
	unpushed := branch.Unpushed()

	commits := make([]api.Commit, 0, len(branch.Commits))
	for _, commit := range branch.Commits {
		commits = append(commits, api.Commit{
			Hash: commit.Hash, Subject: commit.Subject, Unpushed: slices.Contains(unpushed, commit),
		})
	}

	return api.Branch{
		IssueLink:        branch.IssueLink,
		IssueLinkTracker: linkTracker(branch.IssueLink),
		FinishCommands:   finishCommands(branch),
		Name:             branch.Name,
		Detached:         branch.Detached,
		Head:             branch.Head,
		Upstream:         branch.Upstream,
		PushRemote:       branch.PushRemote,
		BaseRemote:       branch.BaseRemote,
		Ahead:            branch.Ahead,
		Behind:           branch.Behind,
		Uncounted:        branch.Uncounted,
		Base:             branch.Base,
		Commits:          commits,
		Operation:        gitOperation(branch.Operation),
		Rebasing:         branch.Rebasing,
	}
}

// gitOperation is a stopped operation in the API's words. A map, not a
// switch, so gobco sees no arm it can never reach, and exhaustive keeps it
// complete.
func gitOperation(operation gitrepo.Operation) api.GitOperation {
	return map[gitrepo.Operation]api.GitOperation{
		gitrepo.OperationNone:       api.GitOperationNone,
		gitrepo.OperationRebase:     api.GitOperationRebase,
		gitrepo.OperationMerge:      api.GitOperationMerge,
		gitrepo.OperationCherryPick: api.GitOperationCherryPick,
		gitrepo.OperationRevert:     api.GitOperationRevert,
	}[operation]
}

// finishCommands are the commands finishing branch runs, or nil for one with
// no branch or no base to finish onto.
func finishCommands(branch gitrepo.Branch) *[]string {
	if branch.Detached || branch.Name == "" || branch.BaseName() == "" {
		return nil
	}

	commands := branch.Finishing().Commands()

	return &commands
}

// linkTracker is where the issue a branch was linked to lives, or nil for a
// branch never linked.
func linkTracker(link string) *api.IssueTracker {
	if link == "" {
		return nil
	}

	tracker := report.TrackerOf(jira.Key(link))

	return &tracker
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
			OriginalPath: optional(change.OriginalPath),
			Kind:         api.ChangeKind(change.Kind()),
			Staged:       change.IsStaged(),
			HasUnstaged:  change.HasUnstaged(),
			Conflicted:   change.Conflicted(),
		})
	}

	return api.ChangeList{Changes: out}
}

// pullDTO maps a pull request.
func pullDTO(pull forge.PullRequest) api.PullRequest {
	return api.PullRequest{
		Number:           pull.Number,
		URL:              pull.URL,
		Title:            pull.Title,
		State:            pullState(pull.State),
		Draft:            pull.Draft,
		Approvals:        pull.Approvals,
		ChangesRequested: pull.ChangesRequested,
		Mergeable:        mergeable(pull.Mergeable),
	}
}

// pullState maps where a pull request stands onto its wire word. A map, so
// exhaustive keeps it complete.
func pullState(state forge.PullState) api.PullRequestState {
	return map[forge.PullState]api.PullRequestState{
		forge.StateOpen:    api.PullRequestStateOpen,
		forge.StateMerging: api.PullRequestStateMerging,
		forge.StateMerged:  api.PullRequestStateMerged,
		forge.StateClosed:  api.PullRequestStateClosed,
	}[state]
}

// reviewQueueDTO maps the review queue onto the wire, the longest-waiting
// first, with the values its filter offers, in order.
func reviewQueueDTO(queue forge.ReviewQueue) api.ReviewQueue {
	requests := forge.OldestFirst(queue.Requests)

	return api.ReviewQueue{
		Available: true, Requests: report.ReviewRequests(requests), Truncated: queue.Truncated,
		FacetOrder: report.ReviewFacets(forge.OfferedReviewFacets(requests)),
	}
}

// noReviewQueue is the answer where there is no forge to ask: not available,
// and empty, with nothing for its filter to offer.
func noReviewQueue() api.ReviewQueue {
	return api.ReviewQueue{
		Available: false, Requests: []api.ReviewRequest{}, Truncated: false, FacetOrder: []api.ReviewFacet{},
	}
}

// ciDTO maps a CI result and its checks.
func ciDTO(status forge.CI) api.CI {
	checks := make([]api.Check, 0, len(status.Checks))
	for _, check := range status.Checks {
		checks = append(checks, api.Check{
			Name: check.Name, State: ciState(check.State), URL: check.URL,
			ID: optional(check.ID), Stage: optional(check.Stage), Reason: optional(check.Reason),
			LogAvailable: optionalTrue(check.LogAvailable),
		})
	}

	return api.CI{
		State:  ciState(status.State),
		Total:  status.Total,
		Done:   status.Done,
		Failed: status.Failed,
		Checks: checks,
	}
}

// ciState is the forge's CI state as the API writes it, in the forge's own
// word for it.
func ciState(state forge.CIState) api.CIState {
	return api.CIState(state.Word())
}

// messagingDTO maps the messaging destination: the service in use, the channel,
// its alternates (an empty list rather than null on the wire), and who a post
// would come from.
func messagingDTO(cfg config.Config, author string) api.MessagingDestination {
	channels := cfg.Messaging.ChannelChoices()
	if channels == nil {
		channels = []string{}
	}

	return api.MessagingDestination{
		Kind:       messagingKind(cfg.Messaging.Kind),
		Service:    cfg.Messaging.Service(),
		Configured: cfg.Messaging.Mode() != config.MessagingNone,
		Channel:    cfg.Messaging.Channel,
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

// mergeable maps the forge's mergeability onto its wire word.
func mergeable(state forge.Mergeability) api.PullRequestMergeable {
	return map[forge.Mergeability]api.PullRequestMergeable{
		forge.MergeUnknown:   api.PullRequestMergeableUnknown,
		forge.MergeClean:     api.PullRequestMergeableClean,
		forge.MergeConflicts: api.PullRequestMergeableConflicts,
	}[state]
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

// optionalTrue is a flag the wire leaves out when it is false.
func optionalTrue(flag bool) *bool {
	if !flag {
		return nil
	}

	return &flag
}

// statusChangesDTO maps the status changes a tracker offers onto the wire,
// each with the fields it needs; never nil, so it goes to the page as [].
func statusChangesDTO(moves []jira.Transition) []api.StatusChange {
	changes := make([]api.StatusChange, 0, len(moves))
	for _, move := range moves {
		fields := make([]api.StatusChangeField, 0, len(move.Fields))
		for _, field := range move.Fields {
			fields = append(fields, statusChangeFieldDTO(field))
		}

		changes = append(changes, api.StatusChange{
			ID: move.ID, Name: move.Name, ToStatus: move.ToStatus,
			ToStatusCategory: report.StatusCategory(move.ToStatusCategory), Fields: fields,
		})
	}

	return changes
}

// statusChangeFieldDTO maps a field a status change needs, with the values it
// allows. Its kind is a map, not a switch, so exhaustive keeps it complete.
func statusChangeFieldDTO(field jira.Field) api.StatusChangeField {
	options := make([]api.FieldOption, 0, len(field.Options))
	for _, option := range field.Options {
		options = append(options, api.FieldOption{ID: option.ID, Name: option.Name})
	}

	kind := map[jira.FieldKind]api.StatusChangeFieldKind{
		jira.FieldUnsupported: api.StatusChangeFieldKindOnlyJira,
		jira.FieldOption:      api.StatusChangeFieldKindOption,
		jira.FieldOptionList:  api.StatusChangeFieldKindOptionList,
		jira.FieldText:        api.StatusChangeFieldKindText,
		jira.FieldUser:        api.StatusChangeFieldKindUser,
		jira.FieldDate:        api.StatusChangeFieldKindDate,
	}[field.Kind]

	return api.StatusChangeField{ID: field.ID, Name: field.Name, Kind: kind, Options: options}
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
func ignoredCredentialDTO(source credentials.IgnoredSource, files config.Files, home string) api.IgnoredCredential {
	return api.IgnoredCredential{
		Where: api.IgnoredCredentialWhere(source.Where.Spelled()),
		File:  optional(source.Where.File(files, home)),
		What:  source.What,
		Fix:   source.Fix(),
	}
}

// onlookerDTO is onlooker as the API gives it: how it watches, where it is
// set, its file written from home where it is one, what sets it, what it is
// at where it is at something, what it sees and what to do about it.
func onlookerDTO(onlooker credentials.Onlooker, files config.Files, home string) api.Onlooker {
	return api.Onlooker{
		Watch: api.OnlookerWatch(onlooker.Watch.Spelled()),
		Where: api.OnlookerWhere(onlooker.Where.Spelled()),
		File:  optional(onlooker.Where.File(files, home)),
		What:  onlooker.What,
		At:    optional(onlooker.At),
		Seen:  onlooker.Seen(files, home),
		Fix:   onlooker.Fix(),
	}
}

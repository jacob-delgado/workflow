// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package tier says once how far each write reaches, for every surface that
// grants an agent less than everything: Read changes nothing, Local changes
// only this machine, Notify reaches the tracker or the forge, where others are
// told, Broadcast posts to a channel, Irreversible cannot be taken back, and
// Credential changes what workflow signs in with. A grant is a ceiling: a
// grant of Notify allows every write up to Notify and none above, and no
// grant reaches past Notify.
//
// A write is named here by the web API's operationId where it is one, and by
// a name of its own where only the command line makes it; a command that
// makes what an operation does names the operation's write. A write named
// nowhere reads as Credential, so a write added without a tier is refused
// rather than allowed.
//
// Bounds say, beside how far, where an agent's write to an issue may land:
// the Jira projects and forge issues its owner gave it.
package tier

import (
	"errors"
	"fmt"
)

// ErrUnknownTier refuses a tier named by no known name.
var ErrUnknownTier = errors.New("no tier goes by that name; use read, local or notify")

// Tier is how far a write reaches, each above the one before it.
type Tier int

const (
	// Read changes nothing.
	Read Tier = iota
	// Local changes only this machine: the repository, its branches.
	Local
	// Notify writes to the tracker or the forge, where others are told of it.
	Notify
	// Broadcast posts to a messaging channel.
	Broadcast
	// Irreversible cannot be taken back: a merge, a change discarded.
	Irreversible
	// Credential changes what workflow signs in with, or where it works.
	Credential
)

// names are the tiers' names, in the order they rise.
func names() []string {
	return []string{"read", "local", "notify", "broadcast", "irreversible", "credential"}
}

// String is the tier's name, or "unknown" for a number no tier has.
func (t Tier) String() string {
	if t < Read || t > Credential {
		return "unknown"
	}

	return names()[t]
}

// ReadOnly reports whether t changes nothing: Read alone.
func (t Tier) ReadOnly() bool {
	return t == Read
}

// Grantable reports whether an agent can be granted t: Read through Notify,
// and no number no tier has.
func (t Tier) Grantable() bool {
	return Read <= t && t <= Notify
}

// Parse is the tier name names, or ErrUnknownTier.
func Parse(name string) (Tier, error) {
	for index, known := range names() {
		if known == name {
			return Tier(index), nil
		}
	}

	return Read, fmt.Errorf("%w: %q", ErrUnknownTier, name)
}

// Write names a write a surface offers an agent.
type Write string

// NoWrite is what a read makes: nothing, at Read. A read names it rather than
// naming no write, so a tool that names none reads as Credential.
const NoWrite Write = "none"

// The writes the web API makes, each spelled as its operationId, so the
// boundary tiers a request by the operation the contract routes it to.
const (
	// LinkPullRequest links the pull request to an issue in the tracker.
	LinkPullRequest Write = "linkPullRequest"
	// TransitionIssue moves an issue on as its pull request opens.
	TransitionIssue Write = "transitionIssue"
	// AddComment comments on an issue.
	AddComment Write = "addComment"
	// ChangeStatus changes an issue's status.
	ChangeStatus Write = "changeStatus"
	// AssignIssue sets an issue's assignee.
	AssignIssue Write = "assignIssue"
	// LogWork logs time spent on an issue.
	LogWork Write = "logWork"
	// StartRun starts a git run: a hook, a rebase, an amend or a fixup.
	StartRun Write = "startRun"
	// SetUpHooks writes the repository's lefthook configuration.
	SetUpHooks Write = "setUpHooks"
	// StopRun stops the git run going.
	StopRun Write = "stopRun"
	// Stage stages a change.
	Stage Write = "stage"
	// Unstage takes a change out of the index.
	Unstage Write = "unstage"
	// Discard throws a change in the working tree away.
	Discard Write = "discard"
	// MergePullRequest merges the pull request.
	MergePullRequest Write = "mergePullRequest"
	// FinishBranch leaves a merged branch, deleting it.
	FinishBranch Write = "finishBranch"
	// RerunChecks runs the pull request's failed checks again.
	RerunChecks Write = "rerunChecks"
	// UpdateConfig saves the configuration file, credentials and all.
	UpdateConfig Write = "updateConfig"
	// SetUp writes a first configuration file.
	SetUp Write = "setUp"
	// RemoveLocalData removes the local databases.
	RemoveLocalData Write = "removeLocalData"
	// LinkPerson keeps whom a code owner is on Slack.
	LinkPerson Write = "linkPerson"
	// ForgetPerson forgets whom a code owner is on Slack.
	ForgetPerson Write = "forgetPerson"
	// SetRepoGroups keeps the Slack groups a repository may tag.
	SetRepoGroups Write = "setRepoGroups"
	// LinkBranchIssue links the branch to an issue.
	LinkBranchIssue Write = "linkBranchIssue"
	// UnlinkBranchIssue takes the branch's link to an issue away.
	UnlinkBranchIssue Write = "unlinkBranchIssue"
	// Checkout switches to a branch.
	Checkout Write = "checkout"
	// CreateBranch starts work on an issue: a branch made and switched to.
	CreateBranch Write = "createBranch"
	// CreateWorktree starts work on an issue in a worktree of its own.
	CreateWorktree Write = "createWorktree"
	// Announce posts the announcement to the channel.
	Announce Write = "announce"
	// CancelQueuedAnnouncement drops the announcement held for CI.
	CancelQueuedAnnouncement Write = "cancelQueuedAnnouncement"
	// Push publishes the branch to its remote.
	Push Write = "push"
	// Commit commits what is staged.
	Commit Write = "commit"
	// EditPullRequest changes the pull request's title, body or reviewers.
	EditPullRequest Write = "editPullRequest"
	// OpenPullRequest pushes the branch and opens its pull request.
	OpenPullRequest Write = "openPullRequest"
	// AddTask adds a Taskwarrior task.
	AddTask Write = "addTask"
	// TrackIssue adds a task for an issue.
	TrackIssue Write = "trackIssue"
	// UndoTasks undoes Taskwarrior's last change.
	UndoTasks Write = "undoTasks"
	// SyncTasks syncs Taskwarrior with its server.
	SyncTasks Write = "syncTasks"
	// StartTask starts a task.
	StartTask Write = "startTask"
	// StopTask stops a task.
	StopTask Write = "stopTask"
	// CompleteTask marks a task done.
	CompleteTask Write = "completeTask"
	// AnnotateTask annotates a task.
	AnnotateTask Write = "annotateTask"
	// ModifyTask changes a task.
	ModifyTask Write = "modifyTask"
	// PostActivity posts the Summary to the channel.
	PostActivity Write = "postActivity"
	// SwitchRepository moves the server to another directory.
	SwitchRepository Write = "switchRepository"
	// AddFavorite keeps a directory as a favorite.
	AddFavorite Write = "addFavorite"
	// RemoveFavorite forgets a favorite.
	RemoveFavorite Write = "removeFavorite"
	// ChooseFolder opens the desktop's folder dialog, for the person at it.
	ChooseFolder Write = "chooseFolder"
	// HandOverAgentSession hands an agent session over to a program.
	HandOverAgentSession Write = "handOverAgentSession"
	// RevokeAgentSession ends an agent session.
	RevokeAgentSession Write = "revokeAgentSession"
	// ApproveWrite approves a write an agent parked, which then runs.
	ApproveWrite Write = "approveWrite"
	// RejectWrite rejects a write an agent parked.
	RejectWrite Write = "rejectWrite"
)

// ParkWrite is a write parked in the store for the person to approve, which
// changes nothing beyond this machine until they do: what workflow mcp's
// announcement, Summary post and merge tools make, and the tier an agent
// session is granted before the web parks one for it. No operation names
// it: the web parks those writes as the operations they are.
const ParkWrite Write = "parkWrite"

// The writes only the command line makes, each named for its command, since
// no operation names them.
const (
	// SecretSet keeps a credential in the keychain, over one kept there.
	SecretSet Write = "secretSet"
	// SecretRemove removes a credential from the keychain.
	SecretRemove Write = "secretRemove"
	// SlackLogin signs in to Slack, keeping the user token it is given.
	SlackLogin Write = "slackLogin"
)

// Writes is every write named here.
func Writes() []Write {
	return []Write{
		LinkPullRequest, TransitionIssue, AddComment, ChangeStatus, AssignIssue, LogWork,
		StartRun, SetUpHooks, StopRun, Stage, Unstage, Discard, MergePullRequest, FinishBranch,
		RerunChecks, UpdateConfig, SetUp, RemoveLocalData, LinkPerson, ForgetPerson, SetRepoGroups,
		LinkBranchIssue, UnlinkBranchIssue, Checkout, CreateBranch, CreateWorktree, Announce,
		CancelQueuedAnnouncement, Push, Commit, EditPullRequest, OpenPullRequest, AddTask,
		TrackIssue, UndoTasks, SyncTasks, StartTask, StopTask, CompleteTask, AnnotateTask,
		ModifyTask, PostActivity, SwitchRepository, AddFavorite, RemoveFavorite, ChooseFolder,
		HandOverAgentSession, RevokeAgentSession, ApproveWrite, RejectWrite, ParkWrite, SecretSet, SecretRemove,
		SlackLogin,
	}
}

// Tier is how far w reaches: Read for NoWrite, and Credential for a write
// named nowhere here, a blank one among them, so one added without a tier is
// refused rather than allowed. A Taskwarrior task is this machine's alone
// until it is synced, and a finish deletes only a branch whose work is
// merged; a switch moves every later write, so it is the owner's. Whom a
// code owner is on Slack and the groups a repository may tag are kept on
// this machine, but they decide whom every later announcement tags, which
// its preview shows from what is kept rather than asks, so they reach as
// far as the post does: the owner's, as broadcast writes.
func (w Write) Tier() Tier {
	switch w {
	case NoWrite:
		return Read
	case StartRun, SetUpHooks, StopRun, Stage, Unstage, FinishBranch,
		LinkBranchIssue, UnlinkBranchIssue, Checkout, CreateBranch, CreateWorktree,
		CancelQueuedAnnouncement, Commit, AddTask, TrackIssue, UndoTasks, StartTask, StopTask,
		CompleteTask, AnnotateTask, ModifyTask, AddFavorite, RemoveFavorite, ParkWrite:
		return Local
	case LinkPullRequest, TransitionIssue, AddComment, ChangeStatus, AssignIssue, LogWork,
		RerunChecks, Push, EditPullRequest, OpenPullRequest, SyncTasks:
		return Notify
	case Announce, PostActivity, LinkPerson, ForgetPerson, SetRepoGroups:
		return Broadcast
	case Discard, MergePullRequest, RemoveLocalData:
		return Irreversible
	case UpdateConfig, SetUp, SwitchRepository, ChooseFolder, HandOverAgentSession, RevokeAgentSession,
		ApproveWrite, RejectWrite, SecretSet, SecretRemove, SlackLogin:
		return Credential
	default:
		return Credential
	}
}

// Parks reports whether w waits for its owner's approval when an agent
// asks for it past what it was granted, rather than being refused: an
// announcement, a Summary post or a merge, which an agent is never granted
// but may ask its owner for. Every other write past an agent's grant is
// refused.
func (w Write) Parks() bool {
	return w == Announce || w == PostActivity || w == MergePullRequest
}

// Destructive reports whether w may replace or remove what was there rather
// than only add to it: a status or an assignee replaced, an issue moved on as
// its pull request opens, history rewritten, a branch, a change, a link or a
// task's state taken away. A write named nowhere here is, so one added
// without saying is taken at its worst; NoWrite is not.
func (w Write) Destructive() bool {
	switch w {
	case NoWrite, LinkPullRequest, AddComment, LogWork, Stage, Unstage, RerunChecks, SetUp,
		Checkout, CreateBranch, CreateWorktree, Announce, Push, Commit, AddTask, TrackIssue,
		SyncTasks, StartTask, StopTask, AnnotateTask, PostActivity, AddFavorite, ChooseFolder,
		HandOverAgentSession, ParkWrite:
		return false
	case TransitionIssue, ChangeStatus, AssignIssue, StartRun, SetUpHooks, StopRun, Discard,
		MergePullRequest, FinishBranch, UpdateConfig, RemoveLocalData, LinkPerson, ForgetPerson,
		SetRepoGroups, LinkBranchIssue, UnlinkBranchIssue, CancelQueuedAnnouncement, EditPullRequest,
		OpenPullRequest, UndoTasks, CompleteTask, ModifyTask, SwitchRepository, RemoveFavorite,
		RevokeAgentSession, ApproveWrite, RejectWrite, SecretSet, SecretRemove, SlackLogin:
		return true
	default:
		return true
	}
}

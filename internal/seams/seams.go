// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package seams declares what a surface asks of each system outside the
// process, one bundle per system. Each is a struct of plain functions over the
// domain packages' own types, and loop's record of an announcement
// (loop.Announced), so a surface never holds a credential, and a test can hand
// it canned answers without a network, a repository or a subprocess. A
// function that does I/O takes the context of whatever asked first — a web
// request's, the command's, the terminal session's — so it stops when its
// asker has gone; seams_test.go names those that take none, and why.
//
// The command line, the terminal interface and the web server all take these
// bundles — the web server's webserver.Deps holds them whole, as cli.WebDeps
// hands them over — so any surface can import them without importing the
// terminal.
// The package therefore imports only the domain packages, internal/loop and
// internal/setup, and nothing that imports a surface. A depguard rule in
// .golangci.yml holds that direction.
package seams

import (
	"context"
	"time"

	"github.com/jacob-delgado/workflow/internal/codeowners"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/hooks"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/taskwarrior"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// Jira is what a surface asks of the issue tracker.
type Jira struct {
	Search func(ctx context.Context, jql string, startAt int) (jira.SearchResult, error)
	// SearchAfter is the page of a list that follows the issue after names, as
	// a page's Next names it, or the list's first page for the zero Cursor.
	SearchAfter func(ctx context.Context, jql string, after jira.Cursor) (jira.SearchResult, error)
	// SearchLenient is Search for a query naming issue keys the tracker may not
	// know — a branch's issue since deleted or hidden — which it skips rather
	// than refusing the whole query.
	SearchLenient func(ctx context.Context, jql string, startAt int) (jira.SearchResult, error)
	Issue         func(ctx context.Context, issueKey jira.Key) (jira.IssueDetail, error)
	Transitions   func(ctx context.Context, issueKey jira.Key) ([]jira.Transition, error)
	Transition    func(ctx context.Context, issueKey jira.Key, to jira.Transition, values []jira.FieldValue) error
	// Comment posts text on an issue, in Jira or on the forge as its key says,
	// exactly as given: what a surface converts it to first is
	// loop.CommentMarkupOf's to decide.
	Comment func(ctx context.Context, issueKey jira.Key, text string) (jira.Comment, error)
	// Assign sets an issue's assignee by username, in Jira or on the forge as
	// its key says.
	Assign func(ctx context.Context, issueKey jira.Key, assignee string) error
	// AddWorklog logs work against an issue: a duration and an optional note.
	AddWorklog func(ctx context.Context, issueKey jira.Key, timeSpent, comment string) (jira.Worklog, error)
	// LinkPullRequest records a pull request as a web link on an issue. Nil when
	// Jira is not configured.
	LinkPullRequest func(ctx context.Context, issueKey jira.Key, pullURL, title string) error
	// LinkedPages is every link on an issue to a page outside the tracker,
	// a Confluence page told from any other, as Jira lists them. A forge
	// issue keeps its links on its own page, so its are none, asking
	// nothing. Nil when there is no tracker.
	LinkedPages func(ctx context.Context, issueKey jira.Key) ([]jira.RemoteLink, error)
	// BrowseURL links an issue for someone to click.
	BrowseURL func(issueKey jira.Key) string
	// Activity is what you did to Jira issues from start up to end, for the
	// Summary. Nil without Jira: a forge issue's is the Forge seam's.
	Activity func(ctx context.Context, start, end time.Time) (jira.Activity, error)
}

// Git is what a surface asks of the repository.
type Git struct {
	Branch func(ctx context.Context) (gitrepo.Branch, error)
	// BranchOnto reads the branch as Branch does, but against base, a branch a
	// pull request is to merge into, so its commits are those past base. Nil
	// when there is no repository.
	BranchOnto func(ctx context.Context, base string) (gitrepo.Branch, error)
	Changes    func(ctx context.Context) ([]gitrepo.Change, error)
	// CommitsBetween is the commits you wrote from start up to end, for the
	// Summary: in the repository workflow is in and in every favorite that is
	// a repository, each read once.
	CommitsBetween func(ctx context.Context, start, end time.Time) []loop.RepositoryCommits
	// Diff reads a changed file's diff against HEAD, line by line, so it can be
	// read before staging. Nil when there is no repository.
	Diff    func(ctx context.Context, change gitrepo.Change) ([]string, error)
	Stage   func(ctx context.Context, change gitrepo.Change) error
	Unstage func(ctx context.Context, change gitrepo.Change) error
	// Discard drops a change from the index and the work tree, which cannot be
	// undone. Nil when there is no repository.
	Discard      func(ctx context.Context, change gitrepo.Change) error
	CreateBranch func(ctx context.Context, name, start string) error
	// Branches lists the local branches; Checkout switches to one. Nil when
	// there is no repository.
	Branches func(ctx context.Context) ([]string, error)
	Checkout func(ctx context.Context, name string) error
	// RemoteBranches lists the branches on the remotes by name, so the pull
	// request's base field can complete to one. Nil when there is no repository.
	RemoteBranches func(ctx context.Context) ([]string, error)
	// ChangedPaths lists the paths the branch changes since it left base, and
	// CodeOwnersAt reads the CODEOWNERS file as base holds it, in the forge's
	// dialect, reporting false when there is none: together they name the
	// owners of a pull request's changes. Nil when there is no repository.
	ChangedPaths func(ctx context.Context, base string) ([]string, error)
	CodeOwnersAt func(ctx context.Context, base string) (codeowners.File, bool, error)
	// RecentSubjects reads the subjects of recent commits, so the commit scope
	// field can complete from the scopes already in use. Nil when there is no
	// repository.
	RecentSubjects func(ctx context.Context) ([]string, error)
	// CreateWorktree creates a branch in a new worktree beside the repository and
	// returns where it put it, so a task can be started without disturbing the
	// current checkout. Nil when there is no repository.
	CreateWorktree func(ctx context.Context, name, start string) (string, error)
	// Fetch updates the base remote's tracking refs — upstream's in a fork's
	// clone, else origin's — so a new branch starts from what it holds now.
	// Nil when there is no repository.
	Fetch func(ctx context.Context) error
	// Commit and Push stream their output, because hooks run inside both.
	Commit func(ctx context.Context, message string) (proc.Output, error)
	Push   func(ctx context.Context, branch string) (proc.Output, error)
	// Amend folds the staged changes into the last commit, keeping its message;
	// Fixup records a fixup! of an earlier commit. Both stream their output,
	// because hooks run inside them. Nil when there is no repository.
	Amend func(ctx context.Context) (proc.Output, error)
	Fixup func(ctx context.Context, hash string) (proc.Output, error)
	// Rebase replays the branch onto base and streams its output. A conflict
	// leaves the repository mid-rebase for the shell. Nil when there is no
	// repository.
	Rebase func(ctx context.Context, base string) (proc.Output, error)
	// Finish finishes a merged branch as finishing says: switch to its base,
	// fast-forward it from the base remote, delete the branch. Nil when there
	// is no repository.
	Finish func(ctx context.Context, finishing gitrepo.Finishing) error
	// MadeAfter is what HEAD holds past the commit merged, the branch's
	// merged pull request, merged at, told apart by what the base remote's
	// branch holds, fetching that commit from the base remote first where
	// this clone lacks it; gitrepo.ErrNotFetched where it cannot. Nil when
	// there is no repository.
	MadeAfter func(ctx context.Context, merged forge.PullRequest) (gitrepo.AfterMerge, error)
	// IssueLinks is every branch linked to an issue by hand, by branch name;
	// LinkIssue links a branch to an issue, and UnlinkIssue forgets its link.
	// Nil when there is no repository.
	IssueLinks  func(ctx context.Context) map[string]string
	LinkIssue   func(ctx context.Context, branch, issueKey string) error
	UnlinkIssue func(ctx context.Context, branch string) error
}

// Forge is what a surface asks of GitHub or GitLab.
type Forge struct {
	// FindPullRequest finds the branch's pull request in the forge's list of
	// its pull requests: an open one, or the merged one that means the branch
	// is finished, passing over one closed unmerged. Nil when there is no
	// forge.
	FindPullRequest func(ctx context.Context, branch string) (forge.PullRequest, bool, error)
	// ReadPullRequest reads the pull request of this number, whatever its
	// state: one just opened, which the forge's list of its branch's pulls,
	// what FindPullRequest reads, may not include yet. Nil when there is no
	// forge, or no read by number, as in a fake: a pull request opened then
	// stands as its open answered until the list includes it.
	ReadPullRequest func(ctx context.Context, number int) (forge.PullRequest, error)
	// CreatePullRequest opens the pull request that request describes, from
	// where its branch's push remote put the branch, with what of the request
	// fell short once it opened; an error is a pull request that did not open.
	// EditPullRequest changes an open one's title and description. Nil when
	// there is no forge.
	CreatePullRequest func(ctx context.Context, request forge.NewPullRequest) (forge.Created, error)
	EditPullRequest   func(
		ctx context.Context, pull forge.PullRequest, edit forge.PullRequestEdit,
	) (forge.PullRequest, error)
	// RewriteDescription changes a pull request's description as rewrite says,
	// from the description as the forge holds it rather than as it is shown,
	// and reports whether rewrite changed it: linking a branch adds the issue's
	// line this way, so nothing else of the author's text changes. Nil when
	// there is no forge.
	RewriteDescription func(
		ctx context.Context, pull forge.PullRequest, rewrite func(body string) (string, bool),
	) (bool, error)
	CheckStatus func(ctx context.Context, pull forge.PullRequest, head string) (forge.CI, error)
	// Rerun re-runs the failed CI on a pull request and reports whether anything
	// was re-run. It needs a write scope the read path does not, so it can be
	// refused where CheckStatus was not. Nil when there is no forge.
	Rerun func(ctx context.Context, pull forge.PullRequest, head string) (bool, error)
	// JobLog reads the end of a failed check's log, for one the forge keeps a
	// log for. Nil when there is no forge.
	JobLog func(ctx context.Context, check forge.Check) (forge.JobLog, error)
	// Merge merges a pull request by a method the repository permits, and
	// MergeMethods lists those methods. Merge needs a write scope the read path
	// does not. Both nil when there is no forge.
	Merge        func(ctx context.Context, pull forge.PullRequest, method forge.MergeMethod) error
	MergeMethods func(ctx context.Context) ([]forge.MergeMethod, error)
	// ReviewRequests lists the pull requests on the forge that ask for your
	// review, across whichever repositories requested you, and whether the
	// forge holds more than it listed.
	ReviewRequests func(ctx context.Context) (forge.ReviewQueue, error)
	Templates      func() []forge.Template
	// Author is who the forge credential belongs to, to say who opened a pull
	// request.
	Author func(ctx context.Context) (string, error)
	// IsGroup reports whether a bare CODEOWNERS name, @acme, is a top-level
	// GitLab group rather than a user, so it is tagged as a team. On GitHub,
	// whose teams are spelled org/team, and with no forge, it asks nothing and
	// answers that the name is a person. Which forge it is follows the
	// settings in effect at each call.
	IsGroup func(ctx context.Context, name string) (bool, error)
	// Kind is the forge the remote points at under the settings workflow
	// started with, so a surface can call a change a "pull request" or a
	// "merge request". A surface that saves forge settings while it runs
	// learns the forge under them from the wiring's UseForgeSettings.
	Kind forge.Kind
	// Activity is what you did on the forge from start up to end, in any
	// repository, for the Summary.
	Activity func(ctx context.Context, start, end time.Time) (forge.Activity, error)
}

// Messaging is what a surface asks of the messaging service.
type Messaging struct {
	// Post sends text to a channel, or to the configured default when channel is
	// empty. A webhook ignores the channel and posts where it is bound.
	Post func(ctx context.Context, channel, text string) error
	// ChannelMembers is everyone in a channel, named as configured — by name or
	// ID — labeled by the name Slack shows for them. The directory reads are
	// bound whatever the settings, since Settings can switch to or from a Slack
	// user token while workflow runs: a read answering
	// messaging.ErrNoCredential means tagging is unavailable under the settings
	// in effect, not that it failed. A nil read means none can be made.
	ChannelMembers func(ctx context.Context, channel string) ([]loop.SlackTarget, error)
	// UserGroups is every user group in the Slack workspace.
	UserGroups func(ctx context.Context) ([]loop.SlackTarget, error)
	// RefreshDirectory drops the directory read so far this session, so the
	// next read asks Slack again.
	RefreshDirectory func()
	// Workspace is the ID of the Slack workspace the user token is for, held
	// with the directory's reads. The store's links are kept per workspace,
	// so a surface reads it before them. It answers messaging.ErrNoCredential
	// as the directory does, and an error when Slack cannot say, when a
	// surface tags no one and says why.
	Workspace func(ctx context.Context) (string, error)
	// Grant is the scopes Slack lists the user token as granted, held with
	// Workspace, so a missing scope tagging needs is told without reading the
	// directory. A grant Slack did not list lacks none.
	Grant func(ctx context.Context) (messaging.Grant, error)
}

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
	// RecordWrite records, in the audit, a write a surface made in this
	// repository, once it returned. A store that keeps nothing, or a dry
	// run's, records nothing.
	RecordWrite func(ctx context.Context, made Written) error
}

// Written is a write a surface made, as the audit records it once it
// returned: the surface it was made on, who asked there, the write by the
// name internal/tier gives it, a credential-free identifier of what it was
// made to, such as an issue key, and how it went.
type Written struct {
	Surface Surface
	Actor   string
	Write   tier.Write
	Subject string
	Outcome Outcome
}

// Surface is where a write recorded was made.
type Surface string

// The surfaces whose writes are recorded. The terminal interface's are not:
// they are the person at the keyboard's own.
const (
	OnCommandLine Surface = "cli"
	OnWeb         Surface = "web"
	OverMCP       Surface = "mcp"
)

// Outcome is how a write recorded went.
type Outcome string

// The outcomes a write is recorded with: done, failed as it ran, or refused
// before it ran.
const (
	WriteDone    Outcome = "done"
	WriteFailed  Outcome = "failed"
	WriteRefused Outcome = "refused"
)

// OutcomeOf is how a write that returned err went: done when err is nil,
// failed otherwise.
func OutcomeOf(err error) Outcome {
	if err != nil {
		return WriteFailed
	}

	return WriteDone
}

// Settings is what a surface asks of the configuration files and the local
// data, to read and change them where it runs. The web server keeps its own
// read of the configuration, for its ETag, and saves through the same
// config.SaveEdit.
type Settings struct {
	// Read reads the configuration files as they are now, every credential
	// masked, and the revision it found them at.
	Read func() (config.Config, config.Revision, error)
	// Save writes an edited configuration over the read made at a revision —
	// a credential left masked or empty standing for the stored one, and each
	// removed written empty — through config.SaveEdit, as the web's Settings
	// saves. Files changed since that read are refused with
	// config.ErrChangedOnDisk. It answers what it wrote, masked, and the
	// revision it left; the session goes on with the configuration it started
	// with.
	Save func(
		ctx context.Context, edited config.Config, removed []config.Credential, over config.Revision,
	) (config.Config, config.Revision, error)
	// LocalData is the store's directory and each database file in it, as
	// workflow db-clean lists them.
	LocalData func(ctx context.Context) (string, []store.DataFile, error)
	// RemoveLocalData removes the files a clean of scope reaches.
	RemoveLocalData func(scope store.CleanScope) error
	// Setup sets up a first configuration file where none applies.
	Setup Setup
	// Ignored is every source of a credential the configuration files name
	// that a keychain leaves unread here, as they were read when the
	// directory was wired, by key and file, never value; none where there
	// is no keychain. A switch, a setup or a save reads them again.
	Ignored credentials.Ignored
	// Onlookers is everyone other than the service a credential is for who
	// can see it, or a request carrying it, here: a proxy, a bundle of
	// certificates, a Slack address and, where the files keep credentials,
	// each one they hold, by variable, key and host, never a credential; as
	// the directory's configuration and the environment named them when it
	// was wired. A switch, a setup or a save reads them again.
	Onlookers credentials.Onlookers
	// Lookout is where Onlookers were looked for, which a hand edit of the
	// files taken up looks at again; none where no keychain was looked for.
	Lookout credentials.Lookout
}

// Setup is what a surface asks to set up a first configuration file where
// none applies, as workflow config init does: where the file may go, the Jira
// token checked, and the file written. Each function is nil where it is not
// wired.
type Setup struct {
	// Offer is where the file may go, and whether the OS keychain can keep
	// the token.
	Offer func() setup.Offer
	// Check asks Jira who the token in settings authenticates as.
	Check func(ctx context.Context, settings config.Jira) (string, error)
	// Write writes the file a request asks for, refusing one already there
	// with setup.ErrExists.
	Write func(ctx context.Context, request setup.Request) (setup.Written, error)
}

// Place is a directory a surface can work in, as it is now: the directory,
// the root of the repository it is in, origin's host and path, and the
// configuration files that apply there.
type Place struct {
	Dir string
	// Root is the repository's root, or "" outside a repository.
	Root string
	// Remote is origin's host and path, or zero when origin is missing or
	// names no repository on a forge.
	Remote forge.Repo
	// Base is the base remote's host and path when the base remote is not
	// origin, as in a fork's clone, and zero otherwise.
	Base   forge.Repo
	Config config.Files
}

// Repositories is what a surface asks of the directories it can work in.
type Repositories struct {
	// Here is where this session works.
	Here Place
	// Home is your home directory, or "" when there is none, which a
	// directory under it is written from.
	Home string
	// Look reads a directory as a Place, refusing one that is not an absolute
	// path to a directory that is there with workdirs' sentinels.
	Look func(ctx context.Context, dir string) (Place, error)
	// Subdirectories is the directories in one whose names start with a
	// prefix in any case, all of them for "", a hidden one only once the
	// prefix starts with its dot.
	Subdirectories func(dir, prefix string) (workdirs.Listing, error)
	// Worktrees is the working trees of the repository this session works
	// in, the main one first, read each time it is asked. Nil outside a
	// repository.
	Worktrees func(ctx context.Context) ([]gitrepo.Worktree, error)
	// ChooseFolder opens the desktop's own folder dialog under ctx and
	// answers the folder chosen in it, as an absolute path,
	// folderdialog.ErrNothingChosen for a dialog closed with none, or
	// folderdialog.ErrCannotShow for one the desktop could not show; the
	// dialog closes when ctx ends. Nil where the desktop offers none.
	ChooseFolder func(ctx context.Context) (string, error)
}

// Hooks is what a surface asks of lefthook.
type Hooks struct {
	// Run runs one hook, streaming its output.
	Run func(ctx context.Context, hook string) (proc.Output, error)
	// Existing reports how the repository stands for setting lefthook up: the
	// hooks git would run that lefthook does not manage, or that it already
	// configures lefthook. A hooks directory git cannot say, outside a
	// repository among others, is an error, not a repository with no hooks.
	Existing func(ctx context.Context) (hooks.Setup, error)
	// Write creates a generated configuration and installs lefthook's hooks.
	Write func(ctx context.Context, generated hooks.Generated) error
	// Configured is the hooks lefthook's merged configuration defines, those
	// a run by hand can stand in for apart from those only git runs, read
	// each time it is asked; none where no lefthook is configured.
	Configured func(ctx context.Context) (hooks.Configured, error)
}

// Tasks is what a surface asks of Taskwarrior. Every function is nil when no
// task program is on PATH and none is configured, or taskwarrior.disabled is
// set, so the Tasks pane and section say so and offer nothing. Anything else is
// settled on first use: a configured program that is not there, one that
// answers as go-task, an older Taskwarrior, one never run, or one whose taskrc
// has a malformed line makes Install and every other function return
// taskwarrior.ErrNotInstalled, ErrNotTaskwarrior, ErrTooOld, ErrNotConfigured
// or ErrRefused, which the surfaces word.
type Tasks struct {
	// Install is the Taskwarrior that answered.
	Install func(ctx context.Context) (taskwarrior.Install, error)
	// Pending is the pending tasks of the active context, most urgent first.
	Pending func(ctx context.Context) (taskwarrior.List, error)
	// Touched is every task of the active context that changed since a time,
	// whatever its status but deleted, for the Summary.
	Touched func(ctx context.Context, since time.Time) ([]taskwarrior.Task, error)
	// Linked is every task linked to an issue and not deleted, whatever the
	// active context hides.
	Linked func(ctx context.Context) ([]taskwarrior.Task, error)
	// Add creates a task from a line in Taskwarrior's grammar and returns its
	// uuid.
	Add func(ctx context.Context, line string) (string, error)
	// Start, Stop and Done change the task a uuid names.
	Start func(ctx context.Context, uuid string) error
	Stop  func(ctx context.Context, uuid string) error
	Done  func(ctx context.Context, uuid string) error
	// Annotate adds text to a task as an annotation.
	Annotate func(ctx context.Context, uuid, text string) error
	// Modify changes a task by a line in Taskwarrior's grammar.
	Modify func(ctx context.Context, uuid, line string) error
	// Undo reverts Taskwarrior's last change and says how much it reverted.
	Undo func(ctx context.Context) (string, error)
	// Sync syncs with the backend the taskrc names, and says what it printed.
	Sync func(ctx context.Context) (string, error)
}

// PageSection names a section of the --web page, one each of the terminal
// interface's panes is shown in: issues, branch, review, messaging, reviews,
// tasks, summary or repositories.
type PageSection string

// KeyAction is one action the terminal interface binds, as its help lists it:
// the action's name, the words the help says it in, the help group it is
// listed under, the key the help shows, and every key that triggers it, with
// ui.keys applied. A surface that offers the same actions reads them here
// rather than keeping a table of its own.
type KeyAction struct {
	Action string
	Help   string
	Group  string
	Shown  string
	Keys   []string
	// Default is the key shown for the action with no ui.keys entry.
	Default string
}

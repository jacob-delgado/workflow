// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package wiring connects the seams every surface shares — the command line's,
// the terminal's and the web's — to the real clients that answer them.
package wiring

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jacob-delgado/workflow/internal/codeowners"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/editor"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/hooks"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/messaging/directory"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tui"
)

// Deps connects the interface to the real Jira, repository, forge, messaging
// service, lefthook and editor. A non-nil log records the outline of every
// request each service makes. The services share one redirect-refusing HTTP
// client, so a change to how it is built is made here once.
//
// Jira finds its token the first time it is asked, so a command that never
// reaches Jira never runs its token command or reads the keychain. The returned Controls'
// ResolveAhead finds it now instead, for the interface and the web server to
// call before they start: once either holds the terminal, a token command that
// asks on it could not be answered. A token not found then is looked for again
// on first use, where its failure is reported. A token_command token Jira
// refuses is fetched again while the interface runs, so a command that would
// ask on the terminal then cannot be answered, as configuration.md warns. The
// Slack user token is asked for on every post, refreshed as it runs out.
//
// Every seam and control does its I/O under the context it is called with,
// and none holds one of its own: what asks decides how long it waits. ctx
// bounds the one look Deps makes itself, for the keychain, which decides
// whether Settings keeps a typed secret there or in the file.
func (e Environment) Deps(
	ctx context.Context, cfg config.Config, where Workspace, log *RequestLog,
) (tui.Deps, Controls) {
	// A look cut short by ctx leaves the store Unknown, which reads no
	// credential and shows none: the session it was for has ended.
	credentialStore, _ := e.CredentialStore(ctx)
	timeout := requestTimeout(cfg)
	httpTransport := httpx.Client(timeout).Do
	settings := &liveForge{settings: cfg.Forge}
	requests := Requests{HTTP: httpTransport, Timeout: timeout}
	setup := forgeSetup{settings: settings.current, where: where, requests: requests, log: log, env: e}
	connect := connectedWith(settings.edition, func(asked context.Context, current forgeEdition) (forgeConnection, error) {
		return connectForge(asked, setup, current.settings)
	})
	jiraClient := newJiraConnection(func(asked context.Context) (jiraConnected, error) {
		//nolint:bodyclose // Wrap only relays the response; the jira client reads and closes its body.
		return e.connectJira(asked, cfg.Jira, log.Wrap("jira", httpTransport))
	})
	messagingSettings := &liveMessaging{settings: cfg.Messaging}
	messagingSet := messagingSetup{
		settings: messagingSettings.current, files: cfg.Layers(), store: credentialStore,
		httpTransport: httpTransport, log: log, env: e,
	}
	slack := directory.New(slackUserClient(messagingSet), time.Now)

	// A failure here is left for first use, which looks again and reports it.
	// The Slack user token needs no finding ahead: no command of the user's is
	// run for it, so none can ask on the terminal once the interface holds it.
	resolveAhead := func(ctx context.Context) {
		if cfg.Jira.Configured() {
			_, _, _ = jiraClient.current(ctx)
		}
	}

	controls := Controls{
		ResolveAhead: resolveAhead, UseForgeSettings: useForgeSettings(settings, where),
		UseMessagingSettings: func(settings config.Messaging) {
			// What was read belongs to the old settings' workspace and token.
			slack.Swap(func() { messagingSettings.replace(settings) })
		},
		//nolint:bodyclose // Wrap only relays the response; the refresh reads and closes its body.
		PlaceSlackCredentials: e.PlaceSlackCredentials(ctx, log.Wrap("slack", httpTransport)),
		KeepSecrets:           e.SecretsKeeper(ctx),
		RemoteHost:            remoteHost(where),
		Credentials:           credentialStore,
		SaveLocks:             e.SaveLocks(),
	}

	deps := tui.Deps{
		Jira:         trackerDeps(cfg, jiraClient, setup, connect),
		Git:          e.gitDeps(where.Root, func() forge.Kind { return ForgeKind(settings.current(), where.Base.URL) }),
		Forge:        forgeDeps(setup, connect),
		Messaging:    messagingDeps(messagingSet, slack),
		Hooks:        e.hookDeps(where.Root),
		Editor:       e.editorDeps(where.Root),
		Store:        storeDeps(e.onDisk(cfg), cfg, where),
		Tasks:        e.taskDeps(cfg.Taskwarrior),
		Repositories: e.repositoriesDeps(cfg, where),
		Settings:     e.settingsDeps(cfg.Layers(), controls),
		Clock:        nil,
		CIInterval:   cfg.CIInterval(),
		Credentials:  credentialStore,
		Notify:       ringTerminal,
		OpenURL:      e.OpenInBrowser,
		Copy:         tea.SetClipboard,
	}
	// Favorites are read from the store as it is, never made, so a dry run's
	// Summary reads them as well.
	deps.Git.CommitsBetween = e.yourCommits(where, readFavorites(e.onDisk(cfg).ReadOnly()))

	return deps, controls
}

// Controls are what a surface asks of the wiring itself, beside the seams.
type Controls struct {
	// ResolveAhead finds the Jira token now, under ctx, rather than on first
	// use.
	ResolveAhead func(ctx context.Context)
	// UseForgeSettings applies forge settings saved while workflow runs — the
	// web's Settings — to every forge call after it, and reports which forge the
	// remote is on under them. The terminal's Settings applies what it saves
	// from the next start, and never calls it.
	UseForgeSettings func(settings config.Forge) forge.Kind
	// UseMessagingSettings applies messaging settings saved while workflow runs
	// — the web's Settings — to every post and Slack directory read after it,
	// dropping what the directory read under the old ones in the same step, so
	// no directory read begins under the new settings and the old reads.
	UseMessagingSettings func(settings config.Messaging)
	// PlaceSlackCredentials keeps a Slack user token's secrets, typed into the
	// web's Settings or the terminal's, outside the file: on macOS it
	// refreshes the token once and saves the pair to the keychain, once the
	// file that holds none of them is written; nil elsewhere, where the file
	// keeps them.
	PlaceSlackCredentials func(ctx context.Context, cfg config.Config) error
	// KeepSecrets keeps each credential typed into the web's Settings or the
	// terminal's in the keychain, in the item for its key and address, so the
	// file saved holds none; nil where there is no keychain, and the file
	// keeps them.
	KeepSecrets func(ctx context.Context, typed []config.TypedSecret) error
	// RemoteHost is the host the workspace's base remote points at, which
	// the forge is reached at and a forge token typed into Settings is kept
	// for; empty where the remote names none.
	RemoteHost string
	// Credentials is where credentials are kept here, as the keychain found
	// once Deps looked says.
	Credentials config.CredentialStore
	// SaveLocks are the locks a save of the configuration, the web's Settings
	// or the terminal's, holds from its revision check through its rename.
	SaveLocks config.SaveLocks
}

// ciFinished is a terminal bell followed by an OSC 9 desktop notification. A
// terminal that understands OSC 9 raises a system notification; the rest ignore
// it. Neither needs a dependency.
const ciFinished = "\a\x1b]9;CI finished\a"

// ringTerminal rings the terminal CI is being watched from. It writes to the
// same standard output the interface draws on, which is the terminal.
func ringTerminal() {
	_, _ = os.Stdout.WriteString(ciFinished)
}

// errUnsafeBrowserURL is a check's address the opener will not run: one that is
// not web, and so could name a local file or be read as a flag by the opener
// rather than handed to a browser.
var errUnsafeBrowserURL = errors.New("refusing to open a non-http(s) URL")

// OpenInBrowser opens a URL through the platform's own opener: a check's page
// on the forge, one keypress away from its line in the interface, or the
// address a Slack login starts at.
//
// It does not wait on the browser the opener starts, nor on an opener that
// runs one in the foreground: only on an opener that fails at once.
func (e Environment) OpenInBrowser(ctx context.Context, raw string) error {
	target, err := safeBrowserURL(raw)
	if err != nil {
		return err
	}

	opener, err := e.found(BrowserCommand(runtime.GOOS, target))
	if err != nil {
		return fmt.Errorf("opening %s: %w", target, err)
	}

	err = proc.Launch(ctx, opener)
	if err != nil {
		return fmt.Errorf("opening %s: %w", target, err)
	}

	return nil
}

// safeBrowserURL is raw when it is a web address, or an error otherwise. The URL
// comes from the forge, so requiring http(s) keeps a hostile response from
// naming a local file or slipping a leading dash the opener would read as a flag.
func safeBrowserURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("%w: %q", errUnsafeBrowserURL, raw)
	}

	return raw, nil
}

// BrowserCommand is the command that opens target, a web URL, on goos: open on
// macOS, and xdg-open on every other platform, each handed the URL as a single
// argument.
func BrowserCommand(goos, target string) proc.Command {
	switch goos {
	case "darwin":
		return proc.Command{Name: "open", Args: []string{target}}
	default:
		return proc.Command{Name: "xdg-open", Args: []string{target}}
	}
}

// requestTimeout is the configured per-request timeout, or the default when none
// is set.
func requestTimeout(cfg config.Config) time.Duration {
	if timeout := cfg.RequestTimeout(); timeout > 0 {
		return timeout
	}

	return config.DefaultRequestTimeout
}

// gitDeps is what a surface asks of the repository, each seam asking git
// under the context it is asked under. CODEOWNERS is read in the dialect of
// the forge kind names at the time of the read, since Settings can change the
// forge while workflow runs.
func (e Environment) gitDeps(root string, kind func() forge.Kind) seams.Git {
	repo := gitrepo.At(e.git, root)

	return seams.Git{
		Branch:         repo.ReadBranch,
		BranchOnto:     repo.ReadBranchOnto,
		Changes:        repo.Status,
		Diff:           repo.Diff,
		Stage:          repo.Stage,
		Unstage:        repo.Unstage,
		Discard:        repo.Discard,
		CreateBranch:   repo.CreateBranch,
		Branches:       repo.LocalBranches,
		Checkout:       repo.Checkout,
		RemoteBranches: repo.RemoteBranches,
		ChangedPaths:   repo.ChangedPaths,
		CodeOwnersAt: func(ctx context.Context, base string) (codeowners.File, bool, error) {
			return repo.CodeOwnersAt(ctx, base, codeOwnersDialect(kind()))
		},
		RecentSubjects: repo.RecentSubjects,
		CreateWorktree: repo.WorktreeAdd,
		Fetch: func(ctx context.Context) error {
			return e.streamToEnd(ctx, gitrepo.FetchCommand(root, repo.BaseRemote(ctx)))
		},
		Commit: func(ctx context.Context, message string) (proc.Output, error) {
			return e.commitWith(ctx, root, message)
		},
		Amend: func(ctx context.Context) (proc.Output, error) { return e.start(ctx, gitrepo.AmendCommand(root)) },
		Fixup: func(ctx context.Context, hash string) (proc.Output, error) {
			return e.start(ctx, gitrepo.FixupCommand(root, hash))
		},
		Push: func(ctx context.Context, branch string) (proc.Output, error) {
			remote, err := repo.PushRemote(ctx, branch)
			if err != nil {
				return proc.Output{}, err
			}

			return e.start(ctx, gitrepo.PushCommand(root, remote, branch))
		},
		Rebase: func(ctx context.Context, base string) (proc.Output, error) {
			return e.start(ctx, gitrepo.RebaseCommand(root, base))
		},
		Finish: func(ctx context.Context, finishing gitrepo.Finishing) error {
			return repo.FinishBranch(ctx, finishing, func() error {
				return e.streamToEnd(ctx, gitrepo.PullCommand(root, finishing.Remote, finishing.Base))
			})
		},
		MadeAfter: func(ctx context.Context, merged forge.PullRequest) (gitrepo.AfterMerge, error) {
			remote := repo.BaseRemote(ctx)

			return repo.MadeAfter(ctx, merged.HeadCommit, remoteBranch(remote, merged.Base), func(ctx context.Context) error {
				return e.fetchRef(ctx, root, remote, kind().HeadRef(merged.Number))
			})
		},
		IssueLinks:  repo.IssueLinks,
		LinkIssue:   repo.SetIssueLink,
		UnlinkIssue: repo.ClearIssueLink,
	}
}

// codeOwnersDialect is the CODEOWNERS dialect of a forge kind. A forge it
// cannot name reads as GitHub, whose rules GitLab's extend.
func codeOwnersDialect(kind forge.Kind) codeowners.Dialect {
	if kind == forge.KindGitLab {
		return codeowners.GitLab
	}

	return codeowners.GitHub
}

// remoteBranch is branch on remote as remote/branch, or empty for a branch
// the forge did not name.
func remoteBranch(remote, branch string) string {
	if branch == "" {
		return ""
	}

	return remote + "/" + branch
}

// fetchRef fetches ref from remote into the repository at root, within
// gitrepo.FetchRefTimeout. A failure names the ref and keeps git's reason, as
// streamToEnd's does.
func (e Environment) fetchRef(ctx context.Context, root, remote, ref string) error {
	_, err := e.CaptureWithin(ctx, gitrepo.FetchRefTimeout, gitrepo.FetchRefCommand(root, remote, ref), nil)
	if err != nil {
		return fmt.Errorf("fetching %s from %s: %w", ref, remote, err)
	}

	return nil
}

// streamToEnd runs a network git command unbounded and waits for it to exit. A
// failure keeps what git printed, which is where its reason is: a network
// error, a base that cannot fast-forward, a credential it could not ask for.
func (e Environment) streamToEnd(ctx context.Context, command proc.Command) error {
	output, err := e.start(ctx, command)
	if err != nil {
		return err
	}

	printed, err := output.Drain()
	if err != nil {
		return fmt.Errorf("%w:\n%s", err, strings.Join(printed, "\n"))
	}

	return nil
}

// commitWith commits with a message written to a private temporary file, which
// is removed once git has exited.
func (e Environment) commitWith(ctx context.Context, root, message string) (proc.Output, error) {
	file, err := os.CreateTemp("", "workflow-commit-*.txt")
	if err != nil {
		return proc.Output{}, fmt.Errorf("writing the commit message: %w", err)
	}

	path := file.Name()
	_, err = file.WriteString(message)

	err = errors.Join(err, file.Close())
	if err != nil {
		_ = os.Remove(path)

		return proc.Output{}, fmt.Errorf("writing the commit message: %w", err)
	}

	output, err := e.start(ctx, gitrepo.CommitCommand(root, path))
	if err != nil {
		_ = os.Remove(path)

		return proc.Output{}, fmt.Errorf("starting git commit: %w", err)
	}

	wait := output.Wait
	output.Wait = func() error {
		defer func() { _ = os.Remove(path) }()

		return wait()
	}

	return output, nil
}

// hookDeps is what a surface asks of lefthook — nothing at all when lefthook
// is not installed, so its actions are not offered.
func (e Environment) hookDeps(root string) seams.Hooks {
	if !e.Available("lefthook") {
		return seams.Hooks{Run: nil, Existing: nil, Write: nil, Configured: nil}
	}

	return seams.Hooks{
		Run: func(ctx context.Context, hook string) (proc.Output, error) {
			return e.start(ctx, hooks.RunCommand(root, hook))
		},
		Existing: func(ctx context.Context) (hooks.Setup, error) {
			dir, err := gitrepo.At(e.git, root).HooksDir(ctx)
			if err != nil {
				return hooks.Setup{}, err
			}

			return hooks.Survey(os.DirFS(dir), os.DirFS(root)), nil
		},
		Write: func(ctx context.Context, generated hooks.Generated) error {
			err := hooks.Write(root, generated)
			if err != nil {
				return err
			}

			return e.installLefthook(ctx, root)
		},
		Configured: func(ctx context.Context) (hooks.Configured, error) {
			return hooks.ReadConfigured(ctx, root, e.runCommand)
		},
	}
}

// installLefthook runs lefthook install in the repository's root, which for a
// test is not this repository.
func (e Environment) installLefthook(ctx context.Context, root string) error {
	output, err := e.start(ctx, hooks.InstallCommand(root))
	if err != nil {
		return fmt.Errorf("installing lefthook: %w", err)
	}

	said, err := output.Drain()
	if err != nil {
		return fmt.Errorf("installing lefthook: %w: %s", err, strings.Join(said, "; "))
	}

	return nil
}

// editorDeps hands text and files to the user's editor.
func (e Environment) editorDeps(root string) tui.EditorDeps {
	return tui.EditorDeps{
		Edit: func(text, help string, done func(string, error) tea.Msg) tea.Cmd {
			return editor.Edit(e.Getenv, root, text, help, done)
		},
		Open: func(file string, line int, done func(error) tea.Msg) tea.Cmd {
			return editor.Open(e.Getenv, root, file, line, done)
		},
		Resolve: func(places []string) map[string]string {
			return editor.Resolve(root, os.DirFS(root), places)
		},
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/tui"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// Connection is a command wired to where it runs: the configuration in effect
// and, when it did not load, why; the repository; the seams over both, and
// what finds their tokens ahead of first use, which only the interface and the
// web server call; and the close of the request log, which the caller defers.
type Connection struct {
	// Config is the configuration in effect.
	Config config.Config
	// LoadErr is why the configuration did not load — config.ErrNotFound
	// when there is no file — or nil.
	LoadErr error
	// Where is the repository the command runs in, or the directory when
	// there is none.
	Where wiring.Workspace
	// Deps are the seams over the configuration and the repository.
	Deps tui.Deps
	// Confluence is what a command asks of the configured Confluence, which
	// no pane of the terminal reads.
	Confluence seams.Confluence
	// Controls are the wiring's own: finding tokens ahead, and applying
	// settings the web's Settings saves.
	Controls wiring.Controls
	// RequestLog records each request, or is nil; a switch wires the next
	// directory to the same log.
	RequestLog *wiring.RequestLog
	// CloseLog closes the request log, which the caller defers.
	CloseLog func()
	// Process is what the wiring read of the process: the home, variables,
	// store and programs the command runs with.
	Process wiring.Environment
}

// Connect wires a command to its working directory, recording each request in
// the --request-log file when one is named. A configuration file that is there but
// cannot be read is refused rather than replaced by the defaults, which would
// act on settings nobody chose; no file at all is not an error.
func Connect(cmd *cobra.Command) (Connection, error) {
	conn, err := ConnectLeniently(cmd)
	if err != nil {
		return Connection{}, err
	}

	err = conn.UnreadConfiguration()
	if err != nil {
		conn.CloseLog()

		return Connection{}, err
	}

	return conn, nil
}

// ConnectLeniently is Connect keeping a configuration that did not load, for
// the interface and the web server, which each show the user why.
func ConnectLeniently(cmd *cobra.Command) (Connection, error) {
	dir, err := WorkingDir(cmd)
	if err != nil {
		return Connection{}, err
	}

	requestLog, closeLog, err := RequestLogFor(cmd)
	if err != nil {
		return Connection{}, err
	}

	conn := ConnectAt(cmd.Context(), cmd, dir, requestLog)
	conn.CloseLog = closeLog

	// Bare workflow opens the terminal interface or the web, which say it
	// on the screen; stderr is behind the one and beside the point of the
	// other.
	if cmd.HasParent() {
		WarnCredentials(cmd, conn.Config.Layers(), conn.Deps.Settings.Ignored, conn.Deps.Settings.Onlookers)
	}

	return conn, nil
}

// ConnectAt wires the directory at dir, which reads its own configuration,
// recording each request in requestLog unless it is nil, and finding where dir
// is, and the keychain the machine offers, under ctx. Under --dry-run its store is only read, and only when it is
// already on disk. It opens nothing, so its close is a no-op.
func ConnectAt(ctx context.Context, cmd *cobra.Command, dir string, requestLog *wiring.RequestLog) Connection {
	process := EnvironmentOf(cmd).Process
	where := process.Locate(ctx, dir)
	// The files are located once, here, so a repository's file made while the
	// connection lives is not seen until the next one.
	loaded, loadErr := LoadCredentialed(ctx, process, where)
	cfg := loaded.Read
	deps, controls := process.Deps(ctx, cfg, where, requestLog)

	deps.Settings.Ignored, deps.Settings.Onlookers = loaded.Ignored, loaded.Onlookers
	deps.Settings.Lookout = loaded.Lookout

	if DryRunRequested(cmd) {
		deps.Store = process.ReadOnlyStore(cfg, where)
	}

	return Connection{
		Config: cfg, LoadErr: loadErr, Where: where, Deps: deps, Confluence: process.ConfluenceDeps(cfg, requestLog),
		Controls: controls, RequestLog: requestLog, CloseLog: func() {}, Process: process,
	}
}

// Credentialed is the configuration that applies in a directory as the
// files hold it, Read, which a save writes back so; as every surface shows
// it where credentials are kept here, Shown; every source of a credential a
// keychain leaves unread there, Ignored, which the wiring never reads;
// everyone else who can see a credential there, Onlookers, as Lookout looks
// for them; and what was found of the machine's keychain, Keychain, which
// says where credentials are kept.
type Credentialed struct {
	Read, Shown config.Config
	Ignored     credentials.Ignored
	Onlookers   credentials.Onlookers
	Lookout     credentials.Lookout
	Keychain    keychain.Finding
}

// Store is where credentials are kept, as the keychain found says: Unknown
// where none was looked for.
func (c Credentialed) Store() config.CredentialStore {
	return credentials.StoreOf(c.Keychain)
}

// LoadCredentialed is the configuration that applies where is, credentialed
// where credentials are kept here, found under ctx; or a repository's file
// naming what only the home file may, refused where there is no keychain.
// What could not be read, or a keychain looked for under ctx and cut short,
// is why.
func LoadCredentialed(ctx context.Context, process wiring.Environment, where wiring.Workspace) (Credentialed, error) {
	cfg, err := config.Load(where.Dir, process.Home)
	if err != nil {
		return Credentialed{Read: cfg, Shown: cfg}, err
	}

	found, err := process.Keychain.Find(ctx)
	if err != nil {
		return Credentialed{Read: config.Default(), Shown: config.Default()}, fmt.Errorf("finding the keychain: %w", err)
	}

	store := credentials.StoreOf(found)
	shown, ignored, err := credentials.Apply(cfg, store)
	ignored = append(ignored, credentials.InEnvironment(store, process.Getenv)...)

	lookout := credentials.Lookout{Store: store, Getenv: process.Getenv, GOOS: runtime.GOOS}

	return Credentialed{
		Read: cfg, Shown: shown, Ignored: ignored, Keychain: found,
		Onlookers: lookout.Onlookers(cfg), Lookout: lookout,
	}, err
}

// WithSetup is the connection offering a first run where it works, with the
// token kept in the keychain found here under ctx, which a dry run never
// stores in.
func (c Connection) WithSetup(ctx context.Context, cmd *cobra.Command) Connection {
	keep := c.Process.Keeper(ctx)
	if DryRunRequested(cmd) {
		keep = nil
	}

	where := setup.Where{WorkDir: c.Where.Dir, HomeDir: ConfigHome(cmd), Locks: c.Controls.SaveLocks}
	c.Deps.Settings.Setup = c.Process.SetupDeps(where, c.RequestLog, c.Controls.Credentials, keep)

	return c
}

// UnreadConfiguration is why the configuration file in effect could not be
// read, or nil when it was read or there is none.
func (c Connection) UnreadConfiguration() error {
	if errors.Is(c.LoadErr, config.ErrNotFound) {
		return nil
	}

	return c.LoadErr
}

// RequestTimeout is the configured request timeout, or the default when none
// is set: it bounds each of doctor's --online checks, so a hung service does
// not hang doctor, and how long a quit waits for the writes in flight.
func RequestTimeout(cfg config.Config) time.Duration {
	return cmp.Or(cfg.RequestTimeout(), config.DefaultRequestTimeout)
}

// OnlineDoer is the transport the tracker and messaging checks travel over: the
// redirect-refusing client, bounded by RequestTimeout.
func OnlineDoer(cfg config.Config) httpx.Doer {
	return httpx.Client(RequestTimeout(cfg)).Do
}

// ForgeNoun names a forge mid-sentence: by its own name, or as the forge when
// the remote does not say which.
func ForgeNoun(kind forge.Kind) string {
	if kind == forge.KindUnknown {
		return "the forge"
	}

	return kind.String()
}

// CompleteAssignedIssues completes an issue command's key with the keys of the
// issues assigned to you, for `workflow branch <tab>` and every command that
// names an issue first. Past the key it offers nothing and asks nothing, and a
// tracker that cannot be reached offers nothing rather than an error.
func CompleteAssignedIssues(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	dir, err := WorkingDir(cmd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	// Completion runs on every <tab>, so it records nothing in a request log.
	conn := ConnectAt(cmd.Context(), cmd, dir, nil)

	result, err := conn.Deps.Jira.Search(cmd.Context(), jira.AssignedToMe, 0)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var keys []string

	for _, issue := range result.Issues {
		if key := string(issue.Key); strings.HasPrefix(key, toComplete) {
			keys = append(keys, key)
		}
	}

	return keys, cobra.ShellCompDirectiveNoFileComp
}

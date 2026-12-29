// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package webserver serves the local web API behind `workflow --web`: the same
// information the terminal interface shows, and the configuration file, over the
// REST surface described by api/openapi.yaml. It reuses the domain seams the TUI
// and the CLI already use — it is another consumer of the wiring, not a second
// implementation — so each write it makes, to the repository, the forge, the
// tracker, the messaging service or the configuration file, goes through the
// seam the terminal's own goes through.
package webserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/handover"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/runs"
	"github.com/jacob-delgado/workflow/internal/webserver/tasks"
)

// Deps is what the server asks of the world: the seam groups internal/seams
// declares, as the terminal interface takes them, and the few the server
// alone asks for. A nil function means the service is not configured. A list
// or snapshot read then answers empty; the issue read answers 422, as no issue
// tracker is configured; a write whose own seam is nil answers 422, as not
// available; and the announcement and pull request drafts, and the announce
// and open writes past that check, answer 409, as there is nothing to announce
// or open, when the branch read or the pull request find is missing.
type Deps struct {
	Jira      seams.Jira
	Git       seams.Git
	Forge     seams.Forge
	Messaging seams.Messaging
	Hooks     seams.Hooks
	Store     seams.Store
	// Tasks is what the server asks of Taskwarrior. A nil Install, or one that
	// fails, answers the task list and the snapshot's summary as not available —
	// never a 404 — and a write with a nil function is refused as unprocessable.
	Tasks seams.Tasks
	// Repositories is where the server works and any other directory read the
	// same way, and your home directory, which Taskwarrior's words can name
	// and an answer shows as ~; none leaves them naming it.
	Repositories seams.Repositories
	// Settings lists and removes the local data, and sets up a first
	// configuration file where none applies; Settings offers that only where
	// its Setup.Write is wired. The server keeps its own read of the
	// configuration, for its ETag, so it never calls Read or Save.
	Settings seams.Settings
	// Clock tells the time, for when the event stream last asked the forge.
	// Nil means the system clock.
	Clock func() time.Time

	// CheckKeys says why the terminal interface would refuse a ui.keys map,
	// or nil where it would start on it. Nil here means no map is checked.
	CheckKeys func(keys map[string]string) error
	// KeyActions is every action the terminal interface's help lists, with a
	// ui.keys map applied, its review noun and its messaging service naming
	// what the help names for them: the keys a page binds, read from the
	// terminal's own bindings. Nil lists none.
	KeyActions func(reviewNoun, messagingService string, overrides map[string]string) []seams.KeyAction
	// PaneSections is the page's section each of the terminal interface's
	// panes is shown in, in the panes' order, as the interface's key check
	// reads it. Nil lists none.
	PaneSections func() []seams.PageSection
	// Unexpected hears each failure the server answers as an internal error —
	// one no class of failure explains, or an answer that could not be
	// written — whose cause the answer leaves out, with the configuration in
	// effect when it failed: a credential taken up since the server started,
	// from a switch or a save in Settings, is that configuration's. Nil says
	// nothing.
	Unexpected func(inEffect config.Config, err error)
	// UseForgeSettings applies forge settings just saved to every forge call
	// after the save, and reports which forge the remote is on under them, so a
	// token, host or kind saved in Settings needs no restart. Nil leaves the
	// forge as it was started.
	UseForgeSettings func(settings config.Forge) forge.Kind
	// UseMessagingSettings applies messaging settings just saved to every post
	// after the save. Nil leaves messaging as it was started.
	UseMessagingSettings func(settings config.Messaging)
	// PlaceSlackCredentials keeps a Slack user token's secrets, typed into
	// Settings, outside the file — refreshing the token once and saving the
	// pair to the keychain — once the file that holds none of them is
	// written. Nil writes them into the file as they came.
	PlaceSlackCredentials func(ctx context.Context, cfg config.Config) error
	// KeepSecrets keeps each credential typed into Settings in the keychain,
	// in the item for its key and address, so the file saved holds none. Nil
	// writes them into the file as they came.
	KeepSecrets func(ctx context.Context, typed []config.TypedSecret) error
	// RemoteHost is the host the repository's base remote points at, which
	// the forge is reached at and a forge token typed into Settings is kept
	// for. Empty leaves forge.host to name it.
	RemoteHost string
	// Credentials is where credentials are kept here: what a read of the
	// configuration shows leaves out every source a keychain ignores. The
	// zero value, Unknown, shows no configuration at all.
	Credentials config.CredentialStore
	// SaveLocks are the locks a save from Settings holds from its revision
	// check through its rename. The zero value takes none.
	SaveLocks config.SaveLocks
	// Reach wires another directory as this one was wired, for a switch; nil
	// where switching is not offered. A setup takes the file up through it,
	// where the server works.
	Reach func(ctx context.Context, dir string) (World, error)
}

// Info is the build and run facts the API reports and the server needs.
type Info struct {
	Version string
	DryRun  bool

	// ForgeKind is the forge the remote points at, resolved from the git remote
	// as the interface resolves it, so the announcement and the browser name a
	// "merge request" on GitLab and a "pull request" elsewhere — the health read
	// carries the words and the sigil to the page. The raw config kind is unset
	// for self-identifying hosts (gitlab.com), so it cannot answer this.
	ForgeKind forge.Kind

	// Repository names the repository the server runs in, as its forge path
	// or its directory, for the groups Settings keeps for it.
	Repository string

	// StreamInterval is how often the event stream re-pushes a snapshot. A zero
	// or negative value takes defaultStreamInterval.
	StreamInterval time.Duration

	// CIInterval, above zero, is how long a forge answer serves the stream in
	// place of timing.ci_interval: a pace quicker than the floor a
	// configuration is held to, which the demo's recording keeps so CI is
	// seen to move on in the time it takes. Zero takes the configuration's.
	CIInterval time.Duration

	// Taskwarrior is the taskwarrior settings Deps.Tasks was bound with when
	// workflow started in or switched to this directory. A change saved since
	// applies at the next start or directory switch, so while the settings in
	// effect differ the task list says so rather than a reason the new
	// settings would not give.
	Taskwarrior config.Taskwarrior
}

// streamInterval is the configured stream cadence, or the default when unset.
func (i Info) streamInterval() time.Duration {
	if i.StreamInterval <= 0 {
		return defaultStreamInterval
	}

	return i.StreamInterval
}

// server implements api.StrictServerInterface over the seams and configuration.
// The configuration is held behind a lock because the write endpoint replaces it
// while read endpoints are serving concurrent requests.
type server struct {
	// Handlers answers the Taskwarrior operations, and the stream's summary
	// of your tasks.
	*tasks.Handlers

	// Runner serves the git runs and lefthook's hooks, and holds the run
	// going, if any.
	*runs.Runner

	deps Deps
	info Info

	// path is the home file, fixed at construction from the trusted location
	// the process resolved; empty where there was none. The write endpoint
	// always saves here and never to a path from the request body, so a
	// client cannot redirect the write — the file location is the server's to
	// decide, not the caller's. key is the repository whose section of it
	// applies here, which a file read or written is laid over the top level
	// for.
	path string
	key  config.RepoKey

	mu sync.RWMutex
	// file is the home file as last read or written, unmasked, every
	// section as it is written, which Settings edits; cfg is the
	// configuration in effect, file with key's section laid over its top
	// level, under mu with it.
	file config.File
	cfg  config.Config

	// saves lets one save of the configuration run at a time, from its check
	// of the basis to its take-up, while mu is held only for those two: Slack
	// or the keychain, which a save may ask, is no reason for a frame to wait.
	saves sync.Mutex

	// forgeKind is the forge the remote is on under the settings in effect,
	// under mu with cfg: info's until a save of the forge settings changes it.
	forgeKind forge.Kind

	// seen is the revision of the file cfg was last read from or written as,
	// under mu with it: a read of the configuration that finds the file at
	// another revision takes the file up as the configuration in effect. A read
	// that finds the file gone leaves both standing and sets gone, so the ETag
	// of that read names the configuration it served, not merely no file.
	seen config.Revision
	gone bool

	// ignored is every source of a credential a keychain leaves unread in
	// the configuration in effect, under mu with cfg: the wiring's list,
	// which the command line warned of, until a hand edit taken up lists
	// the file's again, beside the environment's, which no edit changes. A
	// save leaves it standing, since it reopens the server, which the wiring
	// lists afresh.
	ignored credentials.Ignored
	// onlookers is everyone besides its services who can see a credential
	// here, under mu with cfg, as ignored is: the wiring's list until a hand
	// edit taken up reads the file's credentials again, beside what the
	// environment set.
	onlookers credentials.Onlookers

	// indexWrites queues the page's index writes (a stage, a commit, a new
	// branch, a checkout): git lets one process write the index at a time,
	// and one that finds it taken fails rather than waits. A checkout queues
	// though it refuses the dirty tree any stage leaves: a git run works over
	// the tree it started on, which may be clean.
	indexWrites sync.Mutex

	// keptWrites queues every write to the kept file — the associations and
	// the favorites — and every removal of the local data: a removal takes
	// the kept file away, and a write that lands between would either be lost
	// with it or remake the file the removal was taking away.
	keptWrites sync.Mutex

	// scope is the commit scope learned in this repository, held once read.
	scope scopeCache

	// author is who a post would come from, held once the forge answers.
	author authorCache

	// forgeAnswer is the forge's part of the stream's frames, held for an
	// interval.
	forgeAnswer *forgeCache

	// quiet is how long the pull request's head has reported no check, as
	// the server's reads of its CI count it, a frame's or a write's: each
	// read is taken in only when it was asked after the last read taken in.
	quiet headQuiet

	// opened is each pull request opened here that the forge's list has not
	// yet been seen to include, which a read of its branch reads by number.
	opened *openedPulls

	// issuesHeld is each view's first page of issues, held for an interval.
	issuesHeld *issuesCache

	// assigned is which of the branches' issues the tracker last said are yours.
	assigned assignedCache

	// held is the announcement held until its pull request's CI passes.
	held heldSlot

	// posts is each announcement this server is posting now, held or not.
	posts postsNow

	// worlds holds this server, and replaces it on a switch, closing retired
	// so its event streams end and the page reconnects to the next.
	worlds  *worlds
	retired chan struct{}
}

var _ api.StrictServerInterface = (*server)(nil)

// config returns a copy of the configuration in effect, taken under the read
// lock so a concurrent write endpoint cannot tear it.
func (s *server) config() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.cfg
}

// forgeKindNow is the forge the remote is on under the settings in effect,
// which a save in Settings may have changed since the server started.
func (s *server) forgeKindNow() forge.Kind {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.forgeKind
}

// noun is what the forge calls a proposed change — a merge request on GitLab —
// so what the page is told names it as the page itself does.
func (s *server) noun() string {
	return s.forgeKindNow().Noun()
}

// forgeInterval is how long a forge answer serves the stream: Info's
// CIInterval where it sets one, else timing.ci_interval in the configuration
// in effect, or config.DefaultCIInterval, the terminal's own CI poll.
func (s *server) forgeInterval() time.Duration {
	if s.info.CIInterval > 0 {
		return s.info.CIInterval
	}

	interval := s.config().CIInterval()
	if interval <= 0 {
		return config.DefaultCIInterval
	}

	return interval
}

// now is the time by the clock the server was given.
func (s *server) now() time.Time {
	if s.deps.Clock == nil {
		return time.Now()
	}

	return s.deps.Clock()
}

// browseURL is the issue's page in the tracker, or "" when no tracker link is
// wired.
func (s *server) browseURL(key jira.Key) string {
	if s.deps.Jira.BrowseURL == nil {
		return ""
	}

	return s.deps.Jira.BrowseURL(key)
}

// taskHandlers builds the Taskwarrior operations over the server's seams,
// bound with the taskwarrior settings it started with, taking its fault
// classes, its configuration, its clock, its issue links, its lifetime and
// your home directory.
func (s *server) taskHandlers() *tasks.Handlers {
	return tasks.New(tasks.Seams{Tasks: s.deps.Tasks, Issue: s.deps.Jira.Issue}, s.info.Taskwarrior, tasks.Kit{
		Fault: s.fault, Config: s.taskwarriorSettings, Now: s.now,
		BrowseURL: s.deps.Jira.BrowseURL, Outliving: s.worlds.outliving, Home: s.deps.Repositories.Home,
	})
}

// taskwarriorSettings is the taskwarrior settings in effect.
func (s *server) taskwarriorSettings() config.Taskwarrior {
	return s.config().Taskwarrior
}

// Handler builds the http.Handler that serves the web interface for first,
// the directory it starts in: the API, behind the request boundary
// (internal/webserver/edge), which admits only a request presenting one of
// access's sessions, and an agent session's write only up to the tier it was
// granted,
// with the embedded single-page app, assets, under every other path. The
// server starts from the configuration file at first.Config.Path as
// startingPoint reads it, not from that configuration alone, which the process
// read a moment before. It fails when that file cannot be read, or when the
// embedded spec cannot be loaded or routed, which is a build defect. ctx is
// the server's lifetime: a read ends when its page goes, but a write goes on
// to its end and ends only with ctx.
func Handler(ctx context.Context, first World, assets fs.FS, access Access) (http.Handler, error) {
	held, err := newWorlds(ctx, first, access)
	if err != nil {
		return nil, err
	}

	// The boundary checks each API request against the contract before
	// held.serve takes it, so a write takes the gate a switch waits on, and is
	// held to the directory its page shows, only once it presents the session.
	return edge.Handler(first.Info.DryRun, access.Sessions, assets, edge.Server{Serve: held.serve, Refused: held.refused})
}

// Access is who the server admits, and how it hands an agent session over to
// a program: one for the run, which a switch of directory keeps.
type Access struct {
	// Sessions admits the owner, and each agent session handed over while
	// it lasts.
	Sessions *edge.Sessions
	// URL is where the API is served, which a file handed over names.
	URL string
	// Socket is the Unix socket the API is served on too, which a file
	// handed over names; empty where there is none.
	Socket string
	// Files hands an agent session's file over, and takes it away; nil
	// hands none over.
	Files *handover.Run
}

// startingPoint is the home file the server starts from, with the revision
// it stands for, both from one read of the file at cfg.Path: an edit made
// since the process read cfg is taken up, never paired with the revision of
// a configuration it replaced, or a save over the first read would overwrite
// it. With no file there, cfg stands at the no-file revision. With a file
// that has turned invalid since the process read it, cfg, which the process
// read, also stands at the no-file revision, rather than at a revision
// learned by reading the file again: reads answer 422 until the file is
// fixed, and the first read that finds it valid takes it up.
func startingPoint(cfg config.Config) (config.File, config.Revision, error) {
	loaded, seen, err := config.ReadFile(cfg.Path)
	if errors.Is(err, config.ErrInvalid) {
		return config.File{Config: cfg}, config.Revision{}, nil
	}

	if err != nil {
		return config.File{}, config.Revision{}, err
	}

	if !seen.Exists() {
		return config.File{Config: cfg}, seen, nil
	}

	return loaded, seen, nil
}

// DefaultPort is the port the server listens on when `workflow --web` is given
// no --port. IANA assigns 13579 to no service, and it sits below the range
// Linux and macOS hand out to outgoing connections, so another program is
// unlikely to hold it.
const DefaultPort = 13579

// LoopbackAddr is where the server listens in production, on port: the
// loopback interface only, so the API is reachable from this machine and
// nowhere else.
func LoopbackAddr(port int) string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// readHeaderTimeout bounds how long a client may take to send a request's
// headers, readTimeout how long it may take to send the whole request, its
// body with them, and idleTimeout how long a connection kept open between
// requests waits for the next, so no stuck, stalled or idle connection holds
// a descriptor for good: anyone on this machine can connect without a
// session. A body left unread, as the guard leaves one without the session,
// is read away before the answer goes, so it answers to readTimeout too.
// net/http clears the bound once a request has nothing left to read, its body
// read to its end or none sent, so the event stream and a run's output still
// answer for as long as they last.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	idleTimeout       = time.Minute
)

// shutdownGrace is how long the requests in flight are given to finish once
// the context is canceled: the listener closes at once, so no new request is
// taken meanwhile.
const shutdownGrace = 5 * time.Second

// Serve runs handler on listener until ctx is canceled, then ends the context
// of every request in flight, drains them within shutdownGrace and returns. A
// clean shutdown is not an error. The caller binds the listener, so it can say
// where the server is only once the port is truly its own.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	// Each request's context derives from ctx, so a request in flight, an open
	// event stream above all, ends when the server stops rather than holding
	// the drain for the whole grace.
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	// context.AfterFunc runs the shutdown on the context package's own goroutine
	// when ctx is done, so the server drains without this package starting one.
	// The shutdown uses a fresh context on purpose: ctx is already canceled —
	// that is why we are shutting down — so reusing it would abandon the drain.
	// srv.Serve returns the moment the shutdown begins, so a closed server waits
	// on drained before it returns, or the process would exit mid-drain.
	drained := make(chan struct{})

	//nolint:contextcheck // the shutdown intentionally detaches from the canceled ctx
	stop := context.AfterFunc(ctx, func() {
		defer close(drained)

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()

		// No one is left to act on a failure: the process is ending, and
		// what the grace did not drain ends with it.
		_ = srv.Shutdown(shutdownCtx)
	})
	defer stop()

	err := srv.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		<-drained

		return nil
	}

	return fmt.Errorf("serving the web API: %w", err)
}

// ServeBeside runs handler on listener and on socket alike until ctx is
// canceled, as Serve runs it on one, and stops both once either stops, so
// the run never goes on half served; with a nil socket it is Serve on
// listener alone. A clean shutdown of both is not an error.
func ServeBeside(ctx context.Context, listener, socket net.Listener, handler http.Handler) error {
	if socket == nil {
		return Serve(ctx, listener, handler)
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	socketServed := make(chan error, 1)

	// The socket is served beside the loopback port, on a goroutine of its
	// own, as http.Server serves one listener per call; the loopback port
	// is served here, and whichever stops first stops the other.
	go func() {
		defer stop()

		socketServed <- Serve(ctx, socket, handler)
	}()

	err := Serve(ctx, listener, handler)

	stop()

	return errors.Join(err, <-socketServed)
}

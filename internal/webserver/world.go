// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/lifetime"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
	"github.com/jacob-delgado/workflow/internal/webserver/runs"
)

// HereHeader is the header a page sends on a write naming the directory it
// shows, escaped as a URL path is, so a write from a page that has not noticed a switch is refused
// rather than made in the directory switched to.
const HereHeader = "Workflow-Here"

// WriteNumberHeader is the header every write's answer carries its number
// in: how many writes the server had answered once it landed, it among them,
// which a frame's writes is compared with.
const WriteNumberHeader = "Workflow-Write"

var (
	// errWriteInFlight is a switch asked for while a write is being made,
	// which the switch would leave unknown.
	errWriteInFlight = errors.New("a write is in flight; switch once it has finished")
	// errNoSwitching is a server that was given no way to reach another
	// directory.
	errNoSwitching = errors.New("switching directory is not available here")
)

// World is the server's view of one directory: its seams, the configuration
// read there, and the facts of the run there.
type World struct {
	Deps   Deps
	Config config.Config
	Info   Info
}

// worlds holds the server for the directory worked in, and replaces it with
// another directory's on a switch, or the same directory's wired again. Every
// write but a switch holds gate shared, so a switch, which holds it alone, is
// refused while one runs rather than leaving it unknown.
type worlds struct {
	// lifetime is the server's own: it ends when the server stops, and every
	// write's context ends with it rather than with the write's page.
	lifetime context.Context //nolint:containedctx // the server's lifetime, which a write outlasts its page to end with

	gate sync.RWMutex

	mu      sync.RWMutex
	current *server
	handler http.Handler

	// setups lets one first-run setup, or take-up of a file made, run at a
	// time, so a second waits for the first to write and take its file up,
	// then finds a file applies.
	setups sync.Mutex

	// access is who the run admits, and how it hands agent sessions over,
	// which a switch keeps.
	access Access

	// landed wakes the event streams each time a write here is answered,
	// and counts the writes, so the page shows what it did from the next
	// frame and can tell that frame by its count. It is the worlds', not
	// a server's, so the count goes on across a switch: the switch's own
	// answer is counted before the frames of the directory switched to.
	landed landings
}

// newWorlds serves first under access, for as long as serving lasts, which
// is the lifetime what the server detaches from a page, or starts by itself,
// ends with.
func newWorlds(serving context.Context, first World, access Access) (*worlds, error) {
	held := &worlds{lifetime: lifetime.Within(serving, serving), access: access}

	_, err := held.install(first)
	if err != nil {
		return nil, err
	}

	// The announcement held for CI is lost, unposted, as the server stops,
	// as it is on a switch, so no read is set past its lifetime.
	context.AfterFunc(serving, held.retireServed)

	return held, nil
}

// serve hands a request the contract admitted to the server for the
// directory worked in, carrying the server's lifetime, which what the request
// detaches from its page (a Slack directory read others share, a token's
// refresh) still ends with. A write runs under a context that outlasts its
// page, but one the spec marks as ending with it, and a write but a switch
// holds the gate a switch waits on; a write is refused when the page that
// sent it names another directory.
func (w *worlds) serve(writer http.ResponseWriter, request *http.Request, operation edge.Operation) {
	request = request.WithContext(lifetime.Within(request.Context(), w.lifetime))

	if !edge.IsSafeMethod(request.Method) && !operation.EndsWithItsPage {
		var release context.CancelFunc

		request, release = w.outlivingItsPage(request)
		defer release()
	}

	if !edge.IsSafeMethod(request.Method) && !operation.Switches {
		w.gate.RLock()
		defer w.gate.RUnlock()
	}

	srv, handler := w.served()
	if edge.IsSafeMethod(request.Method) {
		handler.ServeHTTP(writer, request)

		return
	}

	landing := &landingWriter{ResponseWriter: writer, land: w.landed.land, landed: false, status: 0}
	defer func() { srv.audit(request, operation, landing.status) }()

	if showsAnother(request, srv.deps.Repositories.Here.Dir) {
		problem.Write(landing, api.ProblemCodeConflict,
			"the page shows another directory than the server works in; reload it")

		return
	}

	handler.ServeHTTP(landing, request)
}

// refused records a write the boundary refused before it reached serve — an
// agent session's past its tier, or one that did not match the contract —
// in the audit of the directory worked in, as refused, so the attempts an
// agent makes past its grant are recorded beside the writes it made.
func (w *worlds) refused(request *http.Request, operation edge.Operation, status int) {
	srv, _ := w.served()
	srv.audit(request, operation, status)
}

// landings is the signal the event streams wait on for a write to land: a
// channel closed, and replaced, each time one does; and how many have. Its
// zero value is ready to use.
type landings struct {
	mu     sync.Mutex
	signal chan struct{}
	count  int
}

// next is the channel the next write to land closes, and how many writes
// have landed before it: a read begun now is read wholly after each of them.
func (l *landings) next() (<-chan struct{}, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.signal == nil {
		l.signal = make(chan struct{})
	}

	return l.signal, l.count
}

// land tells every stream waiting that a write has landed, readies the
// signal for the next, and answers the write's number: how many writes have
// landed, it among them.
func (l *landings) land() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.signal != nil {
		close(l.signal)
	}

	l.signal = make(chan struct{})
	l.count++

	return l.count
}

// landedDuring reports whether a write has landed since landed was taken.
func landedDuring(landed <-chan struct{}) bool {
	select {
	case <-landed:
		return true
	default:
		return false
	}
}

// landingWriter is a write's response writer that calls land once, as the
// first byte of the answer, its status, is written: the write's effect is
// done by then, and the page has not yet read that it is, so every operation,
// and any added later, wakes the event streams with no handler of its own
// saying so. The number land answers goes out in the answer's
// WriteNumberHeader, and the status is kept, for the audit. It keeps the
// writer's flushing, which a git run's stream needs.
type landingWriter struct {
	http.ResponseWriter

	land   func() int
	landed bool
	status int
}

var _ http.Flusher = (*landingWriter)(nil)

// WriteHeader lands the write, then writes the status, keeping the first.
func (l *landingWriter) WriteHeader(status int) {
	l.landOnce()

	l.status = cmp.Or(l.status, status)
	l.ResponseWriter.WriteHeader(status)
}

// Write lands the write, then writes body, its status 200 when none was
// written before it.
func (l *landingWriter) Write(body []byte) (int, error) {
	l.landOnce()

	l.status = cmp.Or(l.status, http.StatusOK)

	return l.ResponseWriter.Write(body) //nolint:wrapcheck // the write the handler made, as the writer answers it
}

// Flush flushes the writer underneath, when it can.
func (l *landingWriter) Flush() {
	if flusher, ok := l.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap is the writer underneath, for http.ResponseController.
func (l *landingWriter) Unwrap() http.ResponseWriter {
	return l.ResponseWriter
}

// landOnce calls land the first time it is asked, and numbers the answer
// with what it answers, before the answer's headers go.
func (l *landingWriter) landOnce() {
	if !l.landed {
		l.landed = true
		l.Header().Set(WriteNumberHeader, strconv.Itoa(l.land()))
	}
}

// outlivingItsPage is request under a context that goes on when its page
// leaves and ends when the server stops, and the function that releases it
// once the write is answered.
func (w *worlds) outlivingItsPage(request *http.Request) (*http.Request, context.CancelFunc) {
	// A write outlasts its page, and ends only with the server.
	ctx, release := w.outliving(request.Context())

	return request.WithContext(ctx), release
}

// outliving is a context with ctx's values that goes on when ctx ends and ends
// when the server stops, and the function that releases it once what it was
// made for is done. Every request's context derives from the server's
// lifetime, so detaching one from its page alone, never from the server, is
// what lets Serve's drain end on a stop rather than wait out its grace.
func (w *worlds) outliving(ctx context.Context) (context.Context, context.CancelFunc) {
	return lifetime.Until(ctx, w.lifetime)
}

// install builds the server for world and serves it from now on, retiring the
// one before it so its event streams end and the page reconnects.
func (w *worlds) install(world World) (*server, error) {
	file, seen, err := startingPoint(world.Config)
	if err != nil {
		return nil, fmt.Errorf("reading the configuration file: %w", err)
	}

	key := world.Deps.Repositories.Here.RepositoryKey

	srv := &server{
		deps: world.Deps, info: world.Info, path: world.Config.Path, key: key, file: file,
		cfg: file.For(key), seen: seen,
		forgeKind: world.Info.ForgeKind, opened: newOpenedPulls(), worlds: w, retired: make(chan struct{}),
		forgeAnswer: newForgeCache(), issuesHeld: newIssuesCache(), held: heldSlot{current: &heldRound{}},
		ignored: world.Deps.Settings.Ignored, onlookers: world.Deps.Settings.Onlookers,
	}
	srv.Handlers = srv.taskHandlers()
	srv.Runner = runs.New(runs.Seams{Git: world.Deps.Git, Hooks: world.Deps.Hooks},
		srv.unexpected, &srv.indexWrites, w.landed.land)

	strict := api.NewStrictHandlerWithOptions(srv, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.WriteRequestError,
		ResponseErrorHandlerFunc: srv.writeResponseError,
	})

	apiMux := http.NewServeMux()

	// The event stream and a run's output are streaming responses the strict,
	// one-response-object interface cannot express, so they are registered by
	// hand rather than generated.
	apiMux.HandleFunc("GET /api/events", srv.streamEvents)
	apiMux.HandleFunc("POST /api/runs", srv.StartRun)

	apiHandler := api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseRouter:       apiMux,
		ErrorHandlerFunc: problem.WriteRequestError,
	})

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.current != nil {
		close(w.current.retired)
		w.current.held.retire()
	}

	w.current, w.handler = srv, apiHandler

	return srv, nil
}

// retireServed retires the announcement the server for the directory worked
// in holds for CI.
func (w *worlds) retireServed() {
	current, _ := w.served()
	current.held.retire()
}

// served is the server for the directory worked in, and its handler.
func (w *worlds) served() (*server, http.Handler) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	return w.current, w.handler
}

// showsAnother reports a request whose page names a directory, escaped as a
// URL path is, other than here. A header carries bytes rather than text, so
// a directory named outside ASCII arrives escaped; one that does not
// unescape is not the directory here either.
func showsAnother(request *http.Request, here string) bool {
	escaped := request.Header.Get(HereHeader)
	if escaped == "" {
		return false
	}

	shown, err := url.PathUnescape(escaped)

	return err != nil || shown != here
}

// audit records the write request made, which the spec names operation, in
// the audit, by how it was answered, status: done below 400, refused below
// 500, and failed otherwise, or when nothing was answered. It is recorded as
// its caller's, the owner's or an agent session's by the name its owner gave
// it, and by the path it was asked at, which names what it was made to. One
// the audit cannot keep is heard of as unexpected: the write was answered,
// and only its record is missing.
func (s *server) audit(request *http.Request, operation edge.Operation, status int) {
	if s.deps.Store.RecordWrite == nil {
		return
	}

	err := s.deps.Store.RecordWrite(request.Context(), seams.Written{
		Surface: seams.OnWeb, Actor: actorOf(edge.CallerOf(request.Context())), Write: tier.Write(operation.ID),
		Subject: request.URL.Path, Outcome: outcomeOf(status),
	})
	if err != nil {
		s.unexpected(fmt.Errorf("recording a write in the audit: %w", err))
	}
}

// actorOf is who caller is, as the audit names them.
func actorOf(caller edge.Caller) string {
	if agent, presented := caller.Agent(); presented {
		return "agent session " + agent.Name
	}

	return "owner"
}

// outcomeOf is how a write answered status went.
func outcomeOf(status int) seams.Outcome {
	switch {
	case status == 0 || status >= http.StatusInternalServerError:
		return seams.WriteFailed
	case status >= http.StatusBadRequest:
		return seams.WriteRefused
	default:
		return seams.WriteDone
	}
}

// switchTo wires dir as the first directory was wired, under ctx, and serves
// it from now on, refusing while a write is in flight.
func (w *worlds) switchTo(ctx context.Context, dir string) (*server, error) {
	return w.gated(func() (*server, error) { return w.switchHeld(ctx, dir) })
}

// takeUp serves from's directory from now on, as switchTo does under ctx,
// only while from is still the server served, and otherwise answers the one
// served. It checks under the gate, so no switch lands between the check and
// the take-up for it to undo.
func (w *worlds) takeUp(ctx context.Context, from *server) (*server, error) {
	return w.gated(func() (*server, error) {
		if current, _ := w.served(); current != from {
			return current, nil
		}

		return w.switchHeld(ctx, from.deps.Repositories.Here.Dir)
	})
}

// gated runs change holding the gate alone, refusing while a write is in
// flight.
func (w *worlds) gated(change func() (*server, error)) (*server, error) {
	if !w.gate.TryLock() {
		return nil, errWriteInFlight
	}
	defer w.gate.Unlock()

	return change()
}

// switchHeld is switchTo by a caller already holding the gate alone.
func (w *worlds) switchHeld(ctx context.Context, dir string) (*server, error) {
	current, _ := w.served()

	reach := current.deps.Reach
	if reach == nil {
		return nil, errNoSwitching
	}

	world, err := reach(ctx, dir)
	if err != nil {
		return nil, err
	}

	// Where the server's failures are heard stays where it was; what they are
	// masked with is the configuration in effect, handed over at each one.
	if world.Deps.Unexpected == nil {
		world.Deps.Unexpected = current.deps.Unexpected
	}

	return w.install(world)
}

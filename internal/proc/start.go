// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package proc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jacob-delgado/workflow/internal/proc/grace"
	"github.com/jacob-delgado/workflow/internal/proc/pgroup"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// maxLine is the longest line Start delivers whole. A longer one — a minified
// file echoed by a linter, say — fails the scan rather than growing a buffer
// without bound.
const maxLine = 1 << 20

// lineBuffer is how many lines may wait for a reader before the program is made
// to wait instead. leftbehind_test.go's unreadLines must stay above it.
const lineBuffer = 64

// outputGrace is how long a run's output may keep it waiting once the program
// has exited. A process the program left behind — a server a hook backgrounded,
// a daemon that left the group — holds the pipe open long after, so past the
// grace the pipe is closed and the run ends. It counts only the time spent
// waiting on the pipe, never on whoever reads Lines, so a slow reader still
// gets every line the program wrote.
const outputGrace = 2 * time.Second

// Command is a program to run, and where and how to run it.
type Command struct {
	// Dir is the working directory.
	Dir string
	// Name is the program, found on this process's PATH unless Path is set,
	// and the name a failure gives it.
	Name string
	// Path is the program's executable when the caller found it already, on
	// a PATH of its own; empty finds Name on this process's.
	Path string
	Args []string
	// Env is added to this process's own environment rather than replacing it:
	// a git hook needs PATH, HOME and the rest to work at all.
	Env []string
}

// Output is a program's combined output as it arrives, and how it ended.
type Output struct {
	// Lines delivers each line of standard output and standard error in the
	// order the program wrote them, and closes when the program has exited.
	// Once the run gives up on an output a process the program left behind
	// holds past outputGrace, nothing more is delivered: not even a line the
	// program began and never ended.
	Lines <-chan string
	// Wait reports how the program exited. It blocks until then, and until its
	// output has ended: read to the end, cut at a line too long to deliver, or
	// given up on once a process the program left behind has held it
	// outputGrace past the exit. So call it once Lines has closed. Calling it
	// again returns the same result rather than blocking.
	Wait func() error
	// Stop kills this run — the whole process group — without disturbing the
	// context the caller passed, so one hung or unwanted run can be ended on its
	// own. Wait then reports the program as killed. Calling it more than once, or
	// after the program has already exited, does nothing.
	Stop func()
}

// Drain reads every line to the end, neutralized as text a program wrote
// (sanitize.Text), then how the program ended, as Wait reports it: the one way
// a caller that only needs the output once the program is done reads it, so
// every such caller sees the same lines.
func (o Output) Drain() ([]string, error) {
	var lines []string
	for line := range o.Lines {
		lines = append(lines, sanitize.Text(line))
	}

	return lines, o.Wait()
}

// Start runs a program and streams its output, for work long enough that
// someone should see it as it happens: a hook, a push.
//
// Standard output and standard error share one pipe, so a failure appears
// between the lines it followed rather than all at the end. While ctx runs, each
// line waits for its reader, so a reader that goes away and leaves ctx running
// reads Lines to the end, or the program blocks once the lines waiting fill the
// pipe. Canceling ctx kills the program and drains the rest of its output
// unread, so a reader that goes away with ctx never leaves it blocked.
func Start(ctx context.Context, program Command) (Output, error) {
	// A run gets its own cancelable context, a child of the caller's, so Stop can
	// end this run alone while the caller's context — and every other run under
	// it — carries on. Canceling the caller's context still reaches this child.
	runCtx, cancel := context.WithCancel(ctx)

	// A run that never starts leaks its context; a run that does owns it, and the
	// reader releases it when the program exits. started tells the two apart.
	started := false

	defer func() {
		if !started {
			cancel()
		}
	}()

	command, err := build(runCtx, program)
	if err != nil {
		return Output{}, err
	}

	// A streamed program is the kind that spawns children of its own — a push
	// runs ssh, a hook runs whatever it likes — so canceling the context kills
	// the whole group, not the child alone. Run and Capture are quick reads that
	// do not.
	pgroup.Isolate(command)

	reader, writer, err := os.Pipe()
	if err != nil {
		return Output{}, fmt.Errorf("%s: opening a pipe: %w", program.Name, err)
	}

	command.Stdout, command.Stderr = writer, writer

	err = command.Start()
	// The child holds its own copy of the write end. Closing this one is what
	// lets the reader see the end of the output when the child exits.
	_ = writer.Close()

	if err != nil {
		_ = reader.Close()

		return Output{}, fmt.Errorf("%s: %w", program.Name, err)
	}

	lines := make(chan string, lineBuffer)
	done := make(chan error, 1)
	run := stream{
		name: program.Name, command: command, reader: reader,
		sender: &lineSender{mu: sync.Mutex{}, lines: lines, abandoned: make(chan struct{})},
	}

	go func() {
		result := run.follow(runCtx)

		// The program has been reaped; releasing the context now frees it whether
		// or not Stop was ever called, without disturbing that result or firing
		// the group kill on a run that ended on its own.
		cancel()

		done <- result
	}()

	started = true

	// OnceValue so a second Wait returns the same result rather than blocking on
	// a channel the first call already drained.
	return Output{Lines: lines, Wait: sync.OnceValue(func() error { return <-done }), Stop: cancel}, nil
}

// stream is one streamed run as its reader follows it.
type stream struct {
	name    string
	command *exec.Cmd
	reader  *os.File
	sender  *lineSender
}

// follow delivers the run's output until it ends, until a line too long to
// deliver, or until the program has exited and the pipe has kept it waiting
// outputGrace, and reports how the program ended. The program is waited for
// on its own, since a process it left behind can hold the pipe open past its
// exit; how it ended is read once the output is done with, whichever of the
// two came first, and before Lines closes, which Output says it does once the
// program has exited.
func (s stream) follow(ctx context.Context) error {
	wait := sync.OnceValue(s.command.Wait)
	reaped := make(chan struct{})

	go func() {
		_ = wait()

		close(reaped)
	}()

	onPipe := make(chan bool)
	scanned := make(chan error, 1)

	go func() {
		scanned <- deliver(ctx, s.reader, s.sender, s.waiting(onPipe))

		// A program goes on writing past a line too long to deliver, so the
		// rest is read and dropped until the run closes the pipe, never
		// leaving it waiting on a full one, while the run ends with the
		// program as it does once the output ends. Past the output's end
		// there is nothing to read.
		_, _ = io.Copy(io.Discard, s.reader)
	}()

	scanErr := s.watch(reaped, onPipe, scanned)
	waitErr := wait()

	s.sender.close()

	_ = s.reader.Close()

	return exited(s.name, waitErr, scanErr)
}

// waiting is how deliver says it is, or is no longer, waiting on the pipe,
// which stops mattering once the run has abandoned its output.
func (s stream) waiting(onPipe chan<- bool) func(bool) {
	return func(waiting bool) {
		select {
		case onPipe <- waiting:
		case <-s.sender.abandoned:
		}
	}
}

// watch follows the run to the end of its output, counting outputGrace down
// while the program has exited and deliver waits on the pipe, and reports how
// reading the output ended. Past the grace the output is abandoned, so the
// run ends even where a read in progress cannot be ended; follow then closes
// the pipe, which ends that read on Unix.
func (s stream) watch(reaped <-chan struct{}, onPipe <-chan bool, scanned <-chan error) error {
	watch := grace.Start(outputGrace)
	exit := reaped

	var expiry <-chan time.Time

	for {
		var move func(grace.Watch, time.Time) grace.Watch

		select {
		case reading := <-onPipe:
			move = grace.Watch.OffPipe
			if reading {
				move = grace.Watch.OnPipe
			}
		case <-exit:
			exit = nil
			move = grace.Watch.Reaped
		case scanErr := <-scanned:
			return scanErr
		case <-expiry:
			s.sender.abandon()

			return nil
		}

		now := time.Now()
		watch = move(watch, now)
		expiry = countdown(watch, now)
	}
}

// countdown delivers once what is left of the grace has passed, and never
// while the watch is not counting. Each move makes a fresh one, and the one
// it replaces is never read again, so it needs no Stop.
func countdown(watch grace.Watch, now time.Time) <-chan time.Time {
	if watch.Stage() != grace.StageCounting {
		return nil
	}

	return time.After(watch.Left(now))
}

// lineSender hands lines to Lines until the run abandons its output, and drops
// any after, so Lines can close while a read the run abandoned is still in
// progress.
type lineSender struct {
	mu    sync.Mutex
	lines chan string
	// abandoned closes when the run stops waiting for the rest of its output, so
	// a read still in progress delivers nothing more.
	abandoned chan struct{}
}

// send hands a line on unless the output is abandoned or ctx is done, before
// or while it waits for a reader, so the program is never left writing to a
// pipe nobody empties, and no line read once the run is stopped arrives,
// whether or not the reader has room for it. A line read once the output was
// abandoned is dropped: the line a program began and never ended is one,
// finished by the read the run gave up on as it fails. The output is never
// abandoned while a send waits, since the grace that abandons it counts only
// while the run waits on the pipe; and Lines closes only once the output is
// abandoned or deliver is done with it, so a send never meets it closed.
func (s *lineSender) send(ctx context.Context, line string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	select {
	case <-s.abandoned:
		return
	case <-ctx.Done():
		return
	default:
	}

	select {
	case s.lines <- line:
	case <-ctx.Done():
	}
}

// abandon gives up on the rest of the output, so whatever a read in progress
// finishes is dropped.
func (s *lineSender) abandon() {
	close(s.abandoned)
}

// close closes Lines, which follow does once the run is done with its output.
func (s *lineSender) close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	close(s.lines)
}

// deliver sends each line until the output ends, or until a line too long to
// scan, which it reports at once, leaving the rest of the output to its
// caller. Once ctx is done it keeps reading, no longer waiting for a reader
// to send to, so the program is never left writing to a pipe that nobody
// empties. It says through waiting when it starts and stops waiting on the
// pipe.
func deliver(ctx context.Context, output io.Reader, sender *lineSender, waiting func(bool)) error {
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxLine)

	for {
		waiting(true)

		more := scanner.Scan()

		waiting(false)

		if !more {
			break
		}

		sender.send(ctx, scanner.Text())
	}

	err := scanner.Err()
	if err != nil {
		return fmt.Errorf("reading its output: %w", err)
	}

	return nil
}

// ErrExitStatus reports a program that ran and ended with a failure status of
// its own — a refused commit, a rejected push — rather than one that could not
// start, was killed, or could not be read. The error keeps the program's own
// words, "git: exit status 1", so it reads as it always has.
var ErrExitStatus = errors.New("ended with a failure status")

// exitStatusError is a failure status in the process's own words, answering to
// ErrExitStatus as well as to the *exec.ExitError it carries.
type exitStatusError struct {
	exit error
}

var _ error = exitStatusError{}

// Error is the status as the process put it.
func (e exitStatusError) Error() string {
	return e.exit.Error()
}

// Unwrap is both what the status is and the process's error beneath it.
func (e exitStatusError) Unwrap() []error {
	return []error{ErrExitStatus, e.exit}
}

// exitedWithStatus reports a program that exited by itself with a failure
// status, as against one a signal ended.
func exitedWithStatus(waitErr error) bool {
	exit, ok := errors.AsType[*exec.ExitError](waitErr)

	return ok && exit.ExitCode() > 0
}

// exited describes how a program ended. The exit comes first: a program that
// failed matters more than a line too long to show.
func exited(name string, waitErr, scanErr error) error {
	switch {
	case exitedWithStatus(waitErr):
		return fmt.Errorf("%s: %w", name, exitStatusError{exit: waitErr})
	case waitErr != nil:
		return fmt.Errorf("%s: %w", name, waitErr)
	case scanErr != nil:
		return fmt.Errorf("%s: %w", name, scanErr)
	default:
		return nil
	}
}

// Interactive builds a program that takes over the terminal — an editor — for
// the interface to hand the screen to. It is not started here: Bubble Tea
// starts it once it has released the terminal.
func Interactive(program Command) (*exec.Cmd, error) {
	return build(context.Background(), program)
}

// build resolves and assembles a command, in this process's environment
// without the HTTP/2 header logging childEnvironment drops.
func build(ctx context.Context, program Command) (*exec.Cmd, error) {
	path := program.Path
	if path == "" {
		found, err := LookPath(program.Name)
		if err != nil {
			return nil, err
		}

		path = found
	}

	//nolint:gosec // the program is this module's own choice or the user's $EDITOR, never remote input
	command := exec.CommandContext(ctx, path, program.Args...)
	command.Dir = program.Dir
	command.Env = append(childEnvironment(os.Environ()), program.Env...)

	return command, nil
}

// childEnvironment is environ with http2debug taken out of GODEBUG, and
// GODEBUG left out where nothing else is in it. gh and glab are Go programs,
// which under http2debug log every header they send, a token among them, to
// the stderr a failure carries, so a child is never handed it.
func childEnvironment(environ []string) []string {
	child := make([]string, 0, len(environ))

	for _, variable := range environ {
		settings, isGODEBUG := strings.CutPrefix(variable, "GODEBUG=")
		if isGODEBUG {
			settings = withoutHTTP2Debug(settings)
			if settings == "" {
				continue
			}

			variable = "GODEBUG=" + settings
		}

		child = append(child, variable)
	}

	return child
}

// withoutHTTP2Debug is settings, GODEBUG's comma-separated list, without its
// http2debug setting.
func withoutHTTP2Debug(settings string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(settings, ","), func(setting string) bool {
		return strings.HasPrefix(setting, "http2debug=")
	}), ",")
}

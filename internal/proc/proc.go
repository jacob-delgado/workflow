// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package proc runs external programs.
//
// It is the only place in this module that spawns a subprocess. Concentrating
// that here means the gosec exception for a program name held in a variable is
// written once, with its reason, instead of being repeated at every call site
// where it would gradually stop being read.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// ErrNotFound reports a program that is not on PATH.
var ErrNotFound = errors.New("program not found on PATH")

// ErrOutputTooLarge reports a capture stopped because its program wrote
// more to standard output than its bound keeps.
var ErrOutputTooLarge = errors.New("wrote more than the most that is read")

// ErrTimedOut reports a Run stopped because it outlasted its own bound; the
// error names the bound. A run the caller's context ended first — its own
// deadline, a Ctrl-C — does not answer to it.
var ErrTimedOut = errors.New("gave up waiting")

// ExitError is a program that ran and ended with a failure status of its own:
// which program, the status, and what it wrote to standard error, sanitized.
type ExitError struct {
	Program string
	Code    int
	Stderr  string
}

var _ error = (*ExitError)(nil)

// Error is the program, its status and its reason, as git or gh would put it.
func (e *ExitError) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("%s: exit status %d", e.Program, e.Code)
	}

	return fmt.Sprintf("%s: exit status %d: %s", e.Program, e.Code, e.Stderr)
}

// DefaultRunTimeout bounds a Run so a hung quick read — a git status on a dead
// network mount, a gh call to a host that never answers — recovers on its own,
// with an error answering to ErrTimedOut, rather than leaving a pane on
// "loading…" forever. It is generous because a Run is a quick read; streamed
// work (Start) and piped work (Capture) can legitimately run long and are not
// bounded here.
const DefaultRunTimeout = 30 * time.Second

// Run executes name with args and returns what it wrote to standard output,
// within DefaultRunTimeout.
//
// A non-zero exit becomes an error carrying the program's standard error. That
// matters more than it looks: "git failed" without the reason sends the reader
// back to a terminal to run the command again by hand.
func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return RunWithin(ctx, DefaultRunTimeout, name, args...)
}

// RunWithin is Run bounded by an explicit timeout, for a read whose own limit
// differs from the default. The tighter of timeout and ctx's own deadline wins;
// only timeout's own expiry answers to ErrTimedOut.
func RunWithin(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	return runWithin(ctx, timeout, Command{Name: name, Args: args})
}

// RunCommand is Run for a caller that must set the working directory or the
// environment: a git command that touches the network with GIT_TERMINAL_PROMPT
// off, so it fails at once rather than block on a credential prompt nobody
// inside the interface can answer. It is bounded by DefaultRunTimeout like Run.
func RunCommand(ctx context.Context, program Command) ([]byte, error) {
	return runWithin(ctx, DefaultRunTimeout, program)
}

// runWithin runs a program bounded by timeout and returns its standard output,
// or nothing when it fails. The tighter of timeout and ctx's own deadline wins.
func runWithin(ctx context.Context, timeout time.Duration, program Command) ([]byte, error) {
	output, err := captureWithin(ctx, Bounds{Time: timeout}, program, nil)
	if err != nil {
		return nil, err
	}

	return output, nil
}

// Capture runs a program with input on its standard input and returns what it
// wrote to standard output.
//
// Unlike Run it feeds a body in, and it returns the output even on a non-zero
// exit: a tool that answers with data on standard output and signals an HTTP
// error only through its exit status — gh api, glab api — is read either way,
// with its standard error folded into the returned error.
func Capture(ctx context.Context, program Command, input []byte) ([]byte, error) {
	return captureWithin(ctx, Bounds{}, program, input)
}

// CaptureWithin is Capture bounded by timeout, as RunWithin bounds Run; a
// timeout that is not positive leaves it unbounded, as Capture is, and only
// timeout's own expiry answers to ErrTimedOut.
func CaptureWithin(ctx context.Context, timeout time.Duration, program Command, input []byte) ([]byte, error) {
	return captureWithin(ctx, Bounds{Time: timeout}, program, input)
}

// Bounds are how far a capture goes: how long its program may run, and how
// many bytes it keeps of what the program writes to standard output, and of
// what to standard error. A bound that is not positive leaves that side
// unbounded.
type Bounds struct {
	Time   time.Duration
	Output int
}

// CaptureBounded is Capture within bounds. Past bounds.Time the program is
// stopped as CaptureWithin stops it. Once it has written more than
// bounds.Output bytes to standard output it is stopped there and then, and
// the run returns none of that output and an error answering to
// ErrOutputTooLarge, rather than holding an answer of any size whole; what it
// writes to standard error past the bound is left out of its reason. Once the
// program has exited or been stopped, its output is waited on for a moment at
// most, so a process it left behind holding the output open cannot hold the
// run.
func CaptureBounded(ctx context.Context, bounds Bounds, program Command, input []byte) ([]byte, error) {
	return captureWithin(ctx, bounds, program, input)
}

// captureWithin is Capture within bounds, unbounded where they are not
// positive.
//
// The bound travels as the context's cause because Wait reports the killed
// process's own "signal: killed" over the context's error; the cause is what
// tells a run this bound stopped from one the caller's context ended, whose own
// error, context.Canceled or context.DeadlineExceeded, is returned instead. It
// is returned only when the context's kill reached a running program, or the
// context ended before the program started: a program that exited first, with
// a status of its own, reports that status, though the context ended before
// the run returned. A program that wrote past its output bound is stopped
// that way too, and reports it whichever way it then ended.
func captureWithin(ctx context.Context, bounds Bounds, program Command, input []byte) ([]byte, error) {
	if bounds.Time > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeoutCause(ctx, bounds.Time, fmt.Errorf("%w after %s", ErrTimedOut, bounds.Time))
		defer cancel()
	}

	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	command, err := build(ctx, program)
	if err != nil {
		return nil, err
	}

	stopped := recordStop(command)
	bindOutput(command, bounds)
	stdout := &cappedOutput{bound: bounds.Output, stop: stop}
	stderr := &truncatedOutput{bound: bounds.Output}

	command.Stdout, command.Stderr = stdout, stderr

	if len(input) > 0 {
		command.Stdin = bytes.NewReader(input)
	}

	err = command.Run()

	switch {
	case stdout.over:
		return nil, fmt.Errorf("%s: %w", program.Name, context.Cause(ctx))
	case err == nil:
		return stdout.kept.Bytes(), nil
	case stopped.Load(), command.Process == nil && ctx.Err() != nil:
		return stdout.kept.Bytes(), fmt.Errorf("%s: %w", program.Name, context.Cause(ctx))
	default:
		return stdout.kept.Bytes(), failed(program.Name, err, stderr.kept.String())
	}
}

// bindOutput holds a run with an output bound to outputGrace once its program
// has exited or been stopped: a process the program left behind may hold the
// output open long after, and a stopped program's run must end. Without the
// bound a run waits for its output to close, as it always has.
func bindOutput(command *exec.Cmd, bounds Bounds) {
	if bounds.Output > 0 {
		command.WaitDelay = outputGrace
	}
}

// cappedOutput keeps what a program writes up to bound bytes, every byte
// where bound is not positive. A write past it stops the run, with
// ErrOutputTooLarge as its cause, and fails, so the program is read no
// further, though a process it left behind still holds its output open.
type cappedOutput struct {
	kept  bytes.Buffer
	bound int
	stop  context.CancelCauseFunc
	over  bool
}

var _ io.Writer = (*cappedOutput)(nil)

// Write keeps written, or stops the run where it would pass the bound.
func (c *cappedOutput) Write(written []byte) (int, error) {
	if c.bound <= 0 || c.kept.Len()+len(written) <= c.bound {
		// A bytes.Buffer's Write never fails.
		c.kept.Write(written)

		return len(written), nil
	}

	c.over = true
	c.stop(fmt.Errorf("%w (%d bytes)", ErrOutputTooLarge, c.bound))

	return 0, ErrOutputTooLarge
}

// truncatedOutput keeps what a program writes up to bound bytes, every byte
// where bound is not positive, and drops the rest, so the program writes on.
type truncatedOutput struct {
	kept  bytes.Buffer
	bound int
}

var _ io.Writer = (*truncatedOutput)(nil)

// Write keeps what of written fits within the bound.
func (t *truncatedOutput) Write(written []byte) (int, error) {
	fits := written
	if room := t.bound - t.kept.Len(); t.bound > 0 && len(fits) > room {
		fits = fits[:room]
	}

	t.kept.Write(fits)

	return len(written), nil
}

// recordStop reports whether the context's kill reached command's program
// while it ran, which is what tells a stopped program from one that exited by
// itself. A kill that lands as the program exits, before it is reaped, counts
// as the stop.
func recordStop(command *exec.Cmd) *atomic.Bool {
	var stopped atomic.Bool

	kill := command.Cancel
	command.Cancel = func() error {
		err := kill()
		// os/exec asks for the kill only before it has reaped the program, so the
		// kill fails only when the program exits and is reaped in between, a
		// race no test can hold open; the run then reports how the program
		// ended, as one that exited first does.
		stopped.Store(err == nil)

		return err
	}

	return &stopped
}

// failed is how a run nothing stopped ended: an ExitError for a program that
// exited with a status of its own, and otherwise exec's error, a signal say,
// with what the program wrote to stderr.
func failed(name string, err error, stderr string) error {
	reason := strings.TrimSpace(sanitize.Text(stderr))

	exit, ok := errors.AsType[*exec.ExitError](err)
	if ok && exit.Exited() {
		return &ExitError{Program: name, Code: exit.ExitCode(), Stderr: reason}
	}

	if reason == "" {
		return fmt.Errorf("%s: %w", name, err)
	}

	return fmt.Errorf("%s: %w: %s", name, err, reason)
}

// Failure reads a program's non-zero exit out of an error Run, RunCommand or
// Capture returned: its exit code and what it wrote to standard error, and
// whether the error was an exit at all — a program not found, one stopped at
// its bound, or one killed by a signal is not.
func Failure(err error) (int, string, bool) {
	exit, ok := errors.AsType[*ExitError](err)
	if !ok {
		return 0, "", false
	}

	return exit.Code, exit.Stderr, true
}

// LookPath reports where a program is, or an error if it is not on PATH. It is
// exec.LookPath, re-exported so callers wiring a seam do not reach past this
// package for one of its two halves.
func LookPath(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrNotFound, name)
	}

	return path, nil
}

// Available reports whether name can be found on PATH.
func Available(name string) bool {
	_, err := exec.LookPath(name)

	return err == nil
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package clitest runs the workflow command line for a test, as a user or a
// script would type it: each run in a world of its own — a working directory,
// a home and none of the developer's environment but what the test set — with
// a Jira, a gh or glab, and a Slack or webhook that answer as the test scripts
// them, the prompts a guided command reads, the repositories the commands run
// in, made with git itself, and the process readied for the tests by Main. It
// also runs one from a directory that is gone, and holds an output that
// refuses writes for a test to hand cli.Execute. It is the support the command
// tree's packages share for their black-box tests; only tests import it.
package clitest

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// errUnexpectedPrompt is a command reading from the prompt when the test wired
// none.
var errUnexpectedPrompt = errors.New("unexpected prompt read")

// Run executes the command tree in dir and returns everything it printed.
//
// Each run is handed an Environment of its own, run from dir with the test's
// home, Home, and none of the developer's environment, so the tests run side by
// side: see EnvironmentFor and IsolatedEnvironment.
func Run(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()

	return RunGuided(t, dir, UnusedPrompt(t), args...)
}

// RunGuided is Run with a prompt that answers `config init`'s questions.
func RunGuided(t *testing.T, dir string, prompt cmdkit.Prompt, args ...string) (string, error) {
	t.Helper()

	printed, err := RunStreams(t, dir, prompt, args...)

	return printed.Stdout + printed.Stderr, err
}

// Streams is what a command printed, stream by stream.
type Streams struct {
	// Stdout is what the command printed on standard output.
	Stdout string
	// Stderr is what the command printed on standard error.
	Stderr string
}

// RunStreams is RunGuided with the two streams kept apart, for a test that
// says which one a line belongs on: the artifact on stdout, what is said about
// it on stderr.
func RunStreams(t *testing.T, dir string, prompt cmdkit.Prompt, args ...string) (Streams, error) {
	t.Helper()

	return RunStreamsAt(t, Place{Dir: dir, Home: Home(t)}, prompt, args...)
}

// Place is where a run happens: the working directory, and the home directory
// the test chose, for a test that puts something there first; state, when set,
// is $XDG_STATE_HOME, which is otherwise empty; and the keychain's platform,
// which reaches no keychain unless the test sets one, never the machine's.
type Place struct {
	// Dir is the working directory the command runs from.
	Dir string
	// Home is the home directory the test chose.
	Home string
	// State, when set, is $XDG_STATE_HOME.
	State string
	// Keychain, when set, is the platform a keychain is reached on: a
	// system the test names, with a runner of its own.
	Keychain keychain.Platform
	// Input, when set, is what the command reads on standard input.
	Input io.Reader
	// Output, when set, is handed standard output as it is written, beside
	// what the run returns, for a test that answers what it reads.
	Output io.Writer
	// LoginPort, when set, is the port a Slack login listens on; otherwise
	// it listens on a free one.
	LoginPort int
	// LoginWait, when set, is how long a Slack login waits for the browser;
	// otherwise it waits the five minutes a person has.
	LoginWait time.Duration
}

// AskCIEvery has every run of test t, and of its subtests, that waits on CI
// ask about it every interval, in place of the configuration's
// timing.ci_interval, which no file may set short enough for a test to wait
// on.
func AskCIEvery(t *testing.T, interval time.Duration) {
	t.Helper()

	SetVariable(t, ciWaitVariable, interval.String())
}

// RunStreamsAt is RunStreams in the home directory the test chose.
func RunStreamsAt(t *testing.T, where Place, prompt cmdkit.Prompt, args ...string) (Streams, error) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	out := io.Writer(&stdout)
	if where.Output != nil {
		out = io.MultiWriter(&stdout, where.Output)
	}

	err := cli.Execute(args, out, &stderr, prompt, EnvironmentFor(t, where))

	return Streams{Stdout: stdout.String(), Stderr: stderr.String()}, err
}

// WorkdirUnread is what a command says when it cannot name the directory it
// was run from.
const WorkdirUnread = "determining the working directory"

// ErrDirectoryGone is a working directory that cannot be named, as a shell is
// left standing in one when `git worktree remove` deletes the directory it is
// in.
var ErrDirectoryGone = errors.New("getwd: no such file or directory")

// RunFromARemovedDirectory runs the command tree from a working directory that
// cannot be named. The home is the test's, for a configuration put there
// first.
func RunFromARemovedDirectory(t *testing.T, home string, args ...string) (Streams, error) {
	t.Helper()

	env := EnvironmentFor(t, Place{Dir: t.TempDir(), Home: home})
	env.WorkingDir = func() (string, error) { return "", ErrDirectoryGone }

	var stdout, stderr bytes.Buffer

	err := cli.Execute(args, &stdout, &stderr, UnusedPrompt(t), env)

	return Streams{Stdout: stdout.String(), Stderr: stderr.String()}, err
}

// ErrOutputClosed is a stdout whose reader has gone, as when a pipe's far end
// exits early.
var ErrOutputClosed = errors.New("output closed")

// RefusingOutput fails every write.
type RefusingOutput struct{}

var _ io.Writer = RefusingOutput{}

// Write refuses whatever it is handed, writing none of it.
func (RefusingOutput) Write([]byte) (int, error) { return 0, ErrOutputClosed }

// IsolatedEnvironment is the environment every run gets, so nothing of the
// developer's own decides a result or is touched by one: the home is the
// test's — a ~/.workflow.json would stand in for a missing file — and the store
// is kept under it, in $XDG_STATE_HOME only where the test chose one.
func IsolatedEnvironment(where Place) map[string]string {
	return map[string]string{
		"HOME":           where.Home,
		"XDG_STATE_HOME": where.State,
	}
}

// UnusedPrompt fails the test if a command reads from it: only the guided
// `config init` should, and its tests drive it with a scripted prompt instead.
func UnusedPrompt(t *testing.T) cmdkit.Prompt {
	t.Helper()

	fail := func(string) (string, error) {
		t.Error("a command read from the prompt when none was expected")

		return "", errUnexpectedPrompt
	}

	return cmdkit.Prompt{Line: fail, Secret: fail}
}

// WriteFile writes a configuration into home, failing the test if it cannot.
// A run reads it there as the home file: Home is the home Run hands every run.
func WriteFile(t *testing.T, home, contents string) string {
	t.Helper()

	path := filepath.Join(home, config.FileName)

	err := os.WriteFile(path, []byte(contents), config.FileMode)
	if err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	return path
}

// ReadLog is what the request log at path holds, failing the test if it
// cannot be read.
func ReadLog(t *testing.T, path string) string {
	t.Helper()

	contents, err := os.ReadFile(path) //nolint:gosec // the log the test named, in a directory it made
	if err != nil {
		t.Fatalf("reading the request log: %v", err)
	}

	return string(contents)
}

// Redirecting answers every request with a redirect to a sign-in page, as a
// gateway in front of a service does.
func Redirecting(writer http.ResponseWriter, request *http.Request) {
	http.Redirect(writer, request, "https://sso.example.com/login", http.StatusFound)
}

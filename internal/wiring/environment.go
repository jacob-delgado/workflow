// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// Environment is what the wiring reads of the process it serves: the home
// directory, the environment's variables, the directory the store keeps its
// files in, where a program is found, the keychain found on the machine, and
// the desktop its folder dialog is found on.
// The command line builds it from the operating system and hands it over,
// so the wiring never reads the process's own, and a test hands each run one
// of its own.
type Environment struct {
	// Home is the home directory, or "" where there is none.
	Home string
	// Getenv reads an environment variable, "" when it is unset.
	Getenv func(name string) string
	// StateDir is the directory the store keeps its files in, or why there is
	// none, as store.DefaultDir says.
	StateDir func() (string, error)
	// LookPath finds a program on the environment's PATH, or answers
	// proc.ErrNotFound, as proc.LookPath does.
	LookPath func(name string) (string, error)
	// Keychain is the keychain found on the machine, looked for once at the
	// first ask and remembered for the process; the zero Memo, which a
	// test's environment has unless it sets one, finds none.
	Keychain keychain.Memo
	// FolderDialog is the desktop the folder dialog is found on, each time
	// a directory is wired; the zero Desktop, which a test's environment
	// has unless it sets one, finds none, so no test opens a dialog.
	FolderDialog folderdialog.Desktop
	// SlackLoginPort is the port `workflow slack login` listens on for the
	// browser Slack sends back: slackauth.RedirectPort, the one the Slack
	// app registers, as the command line sets it. Zero, which a test's
	// environment has unless it sets one, is a free port, so logins in
	// tests run side by side.
	SlackLoginPort int
	// SlackLoginWait is how long `workflow slack login` waits for Slack to
	// send the browser back. Zero, which every environment has unless a
	// test sets one, is the five minutes the command line gives a person.
	SlackLoginWait time.Duration
	// CIWait is how often a command waiting on CI, `workflow announce
	// --when-green` and `workflow pr --announce`, asks about it, in place of
	// timing.ci_interval. Zero, which every environment has unless a test
	// sets one, is the configuration's; a test sets it to wait no longer
	// than it must, since no file may set the interval under
	// config.MinCIInterval.
	CIWait time.Duration
}

// SaveLocks are the locks every save of the configuration holds, kept in the
// directory the store keeps its files in, so none lands beside a file in a
// working tree.
func (e Environment) SaveLocks() config.SaveLocks {
	dir, err := e.StateDir()
	if err != nil {
		// With no such directory, a save takes no lock.
		return config.SaveLocksIn("")
	}

	return config.SaveLocksIn(dir)
}

// Available reports whether name can be found on the environment's PATH.
func (e Environment) Available(name string) bool {
	_, err := e.LookPath(name)

	return err == nil
}

// Run runs a program found on the environment's PATH and returns its standard
// output, as proc.Run does; a gitrepo.Runner and a forge.Run both.
func (e Environment) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return e.runCommand(ctx, proc.Command{Name: name, Args: args})
}

// CaptureWithin is proc.CaptureWithin over a program found on the
// environment's PATH, as Taskwarrior is asked.
func (e Environment) CaptureWithin(
	ctx context.Context, timeout time.Duration, program proc.Command, input []byte,
) ([]byte, error) {
	found, err := e.found(program)
	if err != nil {
		return nil, err
	}

	return proc.CaptureWithin(ctx, timeout, found, input)
}

// runCommand is proc.RunCommand over a program found on the environment's
// PATH.
func (e Environment) runCommand(ctx context.Context, program proc.Command) ([]byte, error) {
	found, err := e.found(program)
	if err != nil {
		return nil, err
	}

	return proc.RunCommand(ctx, found)
}

// start is proc.Start over a program found on the environment's PATH.
func (e Environment) start(ctx context.Context, program proc.Command) (proc.Output, error) {
	found, err := e.found(program)
	if err != nil {
		return proc.Output{}, err
	}

	return proc.Start(ctx, found)
}

// git runs git, found on the environment's PATH, with its terminal prompts
// turned off. What it runs is quick and local — the fetch, pull and push that
// reach the network stream through start instead — but nothing inside the
// interface could answer a credential prompt, so should one ask, git fails
// rather than seize the terminal. It is the Runner every repository this
// package builds goes through.
func (e Environment) git(ctx context.Context, name string, args ...string) ([]byte, error) {
	return e.runCommand(ctx, proc.Command{Name: name, Args: args, Env: []string{"GIT_TERMINAL_PROMPT=0"}})
}

// found is program with the executable the environment's PATH holds for it,
// and with every git it starts finding a bare repository only where one is
// named.
func (e Environment) found(program proc.Command) (proc.Command, error) {
	path, err := e.LookPath(program.Name)
	if err != nil {
		return proc.Command{}, err
	}

	program.Path = path
	program.Env = slices.Concat(program.Env, e.namedBareOnly())

	return program, nil
}

// namedBareOnly is the environment that sets git's safe.bareRepository to
// explicit, after whatever configuration GIT_CONFIG_COUNT already passes, so
// it reaches every git a program workflow starts runs: git itself, lefthook,
// gh and the hooks they run. A clone can commit a directory laid out as a
// bare repository whose configuration names a work tree and a program, an
// fsmonitor say, for git to run; by default git finds such a directory as a
// repository when it is run there, and runs that program as you. Explicit
// finds a bare repository only where it is named, as a remote's path is, so
// workflow takes such a directory for none. It is passed as configuration
// from the command line, the one place outside your own configuration git
// reads that setting from.
func (e Environment) namedBareOnly() []string {
	index, err := strconv.Atoi(e.Getenv("GIT_CONFIG_COUNT"))
	if err != nil || index < 0 {
		// None passed, or a count git itself would refuse: this one stands alone.
		index = 0
	}

	at := strconv.Itoa(index)

	return []string{
		"GIT_CONFIG_COUNT=" + strconv.Itoa(index+1),
		"GIT_CONFIG_KEY_" + at + "=safe.bareRepository",
		"GIT_CONFIG_VALUE_" + at + "=explicit",
	}
}

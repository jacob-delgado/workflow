// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/lifetime"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// Environment is what a command reads of the process it runs in: the
// directory it was run from and how to move the process to another, and what
// the wiring reads — the home directory, the environment's variables, the
// store's directory and where a program is found. cli.Execute's caller
// builds it from the operating system, so no command reads the process's
// own, and a test hands each run one of its own.
type Environment struct {
	// WorkingDir is the directory the command was run from, or why the
	// operating system cannot name it. A command reads it once, whatever
	// reads it after: its sections, its request log and each directory it
	// names relatively are all read from the one directory.
	WorkingDir func() (string, error)
	// Chdir makes dir the process's working directory, so whatever a session
	// switched there runs — an editor, a hook — starts there.
	Chdir func(dir string) error
	// Process is what the wiring reads of the process.
	Process wiring.Environment
	// Input is the process's standard input, which workflow mcp reads its
	// requests from; nil reads as an input already at its end.
	Input io.Reader
	// warned are the ignored sources a run has warned of, so each is said
	// once however often the run loads; HandOver gives it one.
	warned *warnedSources
}

// warnedSources are the sentences a run has warned with.
type warnedSources struct {
	lock sync.Mutex
	said map[string]bool
}

// first reports a sentence not yet warned with, and notes it.
func (w *warnedSources) first(sentence string) bool {
	w.lock.Lock()
	defer w.lock.Unlock()

	seen := w.said[sentence]
	w.said[sentence] = true

	return !seen
}

// newWarned is a run that has warned of nothing yet.
func newWarned() *warnedSources {
	return &warnedSources{said: map[string]bool{}}
}

// WarnCredentials warns, on stderr, of each source of a credential in
// ignored, read from files, and of each address off this machine in
// onlookers the files send a secret to, that this run has not warned of
// yet: one warning each, never a value or a login, which --quiet keeps. The
// other onlookers, a proxy, certificates and the credentials every program
// can read, hold for every command a machine runs, so doctor, the terminal's
// footer and the web's banner name them instead.
func WarnCredentials(
	cmd *cobra.Command, files config.Files, ignored credentials.Ignored, onlookers credentials.Onlookers,
) {
	env := EnvironmentOf(cmd)

	for _, source := range ignored {
		warnOnce(cmd, source.Sentence(files, env.Process.Home))
	}

	for _, onlooker := range onlookers {
		if onlooker.Watch == credentials.WatchSlackAddress {
			warnOnce(cmd, onlooker.Sentence(files, env.Process.Home))
		}
	}
}

// warnOnce warns of sentence, on stderr, unless this run has already.
func warnOnce(cmd *cobra.Command, sentence string) {
	if EnvironmentOf(cmd).warned.first(sentence) {
		NotesOf(cmd).Warn(sentence)
	}
}

// InputOf is the standard input the command cmd runs with, or, where its
// Environment names none, an input already at its end.
func InputOf(cmd *cobra.Command) io.Reader {
	input := EnvironmentOf(cmd).Input
	if input == nil {
		return strings.NewReader("")
	}

	return input
}

// environmentKey is what a command's context keeps its Environment under.
type environmentKey struct{}

// HandOver puts env in the context of the command cmd runs, which every
// command under the root reads it from: the root does this before any
// command's own work starts, once it has refused --quiet beside --verbose.
// The working directory is read at the first ask and answered from then on
// as it was then. The context also carries itself as the lifetime of what the
// command detaches from its asker (a Slack directory read, a token's
// refresh), so a signal ends that too.
func HandOver(cmd *cobra.Command, env Environment) error {
	err := checkVoice(cmd)
	if err != nil {
		return err
	}

	env.WorkingDir = sync.OnceValues(env.WorkingDir)
	env.warned = newWarned()
	running := cmd.Context()
	cmd.SetContext(context.WithValue(lifetime.Within(running, running), environmentKey{}, env))

	return nil
}

// errNoEnvironment is a command run without the environment it runs in: from
// a tree built only to walk, or under a persistent hook of its own, which
// keeps the root's from handing it over.
var errNoEnvironment = errors.New("the command was run without the environment it runs in")

// EnvironmentOf is the Environment the command cmd runs in, or, when none was
// handed over, one that answers every question with errNoEnvironment.
func EnvironmentOf(cmd *cobra.Command) Environment {
	env, handed := cmd.Context().Value(environmentKey{}).(Environment)
	if !handed {
		return NoEnvironment()
	}

	return env
}

// NoEnvironment is the environment of a command that has none: it names no
// directory, home or variable, finds no program, and moves nowhere.
func NoEnvironment() Environment {
	return Environment{
		WorkingDir: func() (string, error) { return "", errNoEnvironment },
		Chdir:      func(string) error { return errNoEnvironment },
		Process: wiring.Environment{
			Home:     "",
			Getenv:   func(string) string { return "" },
			StateDir: func() (string, error) { return "", errNoEnvironment },
			LookPath: func(string) (string, error) { return "", fmt.Errorf("%w: %w", proc.ErrNotFound, errNoEnvironment) },
		},
		warned: newWarned(),
	}
}

// WorkingDir is the directory the command cmd runs in was run from, or why it
// cannot be named: the one place a command reads it.
func WorkingDir(cmd *cobra.Command) (string, error) {
	dir, err := EnvironmentOf(cmd).WorkingDir()
	if err != nil {
		return "", fmt.Errorf("determining the working directory: %w", err)
	}

	return dir, nil
}

// FromWorkingDir is path, or where it leads from the directory the command
// cmd runs in was run from when it is relative to that, as a shell would read
// it there.
func FromWorkingDir(cmd *cobra.Command, path string) (string, error) {
	if !relativeToWorkingDir(path) {
		return path, nil
	}

	dir, err := WorkingDir(cmd)
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, path), nil
}

// relativeToWorkingDir reports that path leads from the working directory, as
// every path but an absolute one does.
func relativeToWorkingDir(path string) bool {
	return !filepath.IsAbs(path)
}

// LoadFromEnvironment loads the configuration that applies where cmd runs,
// searching up from its working directory to the repository root and then
// the home directory, as it is shown where credentials are kept here, and
// warns as WarnCredentials does. A missing
// or unreadable file, or a working directory that cannot be named, is
// reported through the error.
func LoadFromEnvironment(cmd *cobra.Command) (config.Config, error) {
	workDir, err := WorkingDir(cmd)
	if err != nil {
		return config.Config{}, err
	}

	process := EnvironmentOf(cmd).Process
	loaded, err := LoadCredentialed(cmd.Context(), process, process.Locate(cmd.Context(), workDir))
	WarnCredentials(cmd, loaded.Read.Layers(), loaded.Ignored, loaded.Onlookers)

	return loaded.Shown, err
}

// ConfigHome is the home directory a configuration falls back to, or "" for
// none. A machine without a home directory is unusual but not a failure: the
// working directory alone is still a valid place to find a configuration.
func ConfigHome(cmd *cobra.Command) string {
	return EnvironmentOf(cmd).Process.Home
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Command workflow runs your Jira, Git forge and messaging workflow from the
// terminal.
package main

import (
	"bufio"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// main runs the command and exits with its status; the command has said its
// error, if any, itself.
func main() {
	os.Exit(cli.ExitStatus(cli.Execute(os.Args[1:], os.Stdout, os.Stderr, terminalPrompt(), processEnvironment())))
}

// processEnvironment is the process workflow runs in, as the operating system
// tells it: the one place a command's working directory, home, variables,
// store, programs, keychain and folder dialog are read from it.
func processEnvironment() cmdkit.Environment {
	// A machine without a home directory is unusual but not a failure: the
	// working directory alone is still a valid place to find a configuration.
	home, _ := os.UserHomeDir()

	return cmdkit.Environment{
		WorkingDir: os.Getwd,
		Chdir:      os.Chdir,
		Process: wiring.Environment{
			Home: home, Getenv: os.Getenv, StateDir: store.DefaultDir, LookPath: proc.LookPath,
			Keychain: keychain.Remembered(keychain.System()), FolderDialog: folderdialog.System(),
		},
	}
}

// terminalPrompt answers a command's questions from the terminal: a visible
// line through a reader shared across prompts, a secret read without echo, and
// whether a stream is a terminal, by x/term. The check lives here, in the
// untested main, because a real terminal is what a test cannot make;
// composing in the editor comes from its own package.
func terminalPrompt() cmdkit.Prompt {
	reader := bufio.NewReader(os.Stdin)

	return cmdkit.Prompt{
		Line:       cli.LineReader(reader, os.Stderr),
		Secret:     cli.SecretReader(os.Stdin, os.Stderr),
		Input:      reader,
		IsTerminal: isTerminal,
	}
}

// isTerminal reports whether stream is a terminal that can erase a line: a
// file x/term says is one, under any TERM but dumb, which has no erase.
func isTerminal(stream io.Writer) bool {
	file, ok := stream.(*os.File)

	return ok && term.IsTerminal(int(file.Fd())) && os.Getenv("TERM") != "dumb"
}

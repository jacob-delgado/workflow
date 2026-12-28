// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Command workflow runs your Jira, Git forge and messaging workflow from the
// terminal.
package main

import (
	"os"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// main runs the command and exits with its status; the command has said its
// error, if any, itself.
func main() {
	prompt := cli.TerminalPrompt(os.Stdin, os.Stderr, os.Getenv)

	os.Exit(cli.ExitStatus(cli.Execute(os.Args[1:], os.Stdout, os.Stderr, prompt, processEnvironment())))
}

// processEnvironment is the process workflow runs in, as the operating system
// tells it: the one place a command's working directory, home, variables,
// store, programs, keychain, folder dialog and standard input are read from
// it, and the port a Slack login listens on is set.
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
			SlackLoginPort: slackauth.RedirectPort,
		},
		Input: os.Stdin,
	}
}

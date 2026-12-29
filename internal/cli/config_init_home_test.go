// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
)

func TestConfigInitInARepositoryWritesTheHomeFile(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.FeatureRepo(t)
	home := clitest.Home(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	written := filepath.Join(home, config.FileName)

	_, statErr := os.Stat(written)
	if err != nil || statErr != nil {
		t.Fatalf("config init = %v, home file %v; want %s written", err, statErr, written)
	}

	_, statErr = os.Lstat(filepath.Join(repo, config.FileName))
	if !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("config init left a file in the repository (%v)", statErr)
	}

	if !strings.Contains(printed.Stderr, "Wrote "+written) {
		t.Errorf("config init said:\n%s\nwant it to name %s", printed.Stderr, written)
	}
}

func TestConfigInitHasNoGlobalFlag(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	// Act
	_, err := clitest.Run(t, dir, "config", "init", "--template", "--global")

	// Assert
	wantExit(t, err, 2)

	_, statErr := os.Lstat(filepath.Join(clitest.Home(t), config.FileName))
	if !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("config init --global wrote a file (%v), want the flag refused and nothing written", statErr)
	}
}

// A home directory laid out as a bare repository, as an archive unpacks,
// names a program for git to run when it reads the index, as asking whether
// the file written there is ignored does.
func TestConfigInitTemplateRunsNoProgramAHomeLaidOutAsABareRepositoryNames(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.Home(t)
	ran := filepath.Join(t.TempDir(), "fsmonitor-ran")
	clitest.Git(t, home, "init", "--quiet", "--bare", ".")
	clitest.Git(t, home, "config", "core.bare", "false")
	clitest.Git(t, home, "config", "core.worktree", home)
	clitest.Git(t, home, "config", "core.fsmonitor", "touch '"+ran+"'; false")

	// Act
	printed, err := clitest.RunStreams(t, t.TempDir(), clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	_, statErr := os.Stat(ran)
	if err != nil || statErr == nil {
		t.Errorf("config init --template = %v, said:\n%s\nwant the file written and the bare repository's "+
			"fsmonitor never run (ran: %t)", err, printed.Stderr, statErr == nil)
	}
}

func TestConfigInitTemplateWhereTheHomeDirectoryIsNotThereSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	home := filepath.Join(t.TempDir(), "gone")
	where := clitest.Place{Dir: t.TempDir(), Home: home}

	// Act
	_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	path := filepath.Join(home, config.FileName)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), path) {
		t.Errorf("config init --template = %v, want it to name %s, which could not be made", err, path)
	}
}

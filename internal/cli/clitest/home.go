// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package clitest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// Home is test t's home directory, which every run of t that names none of
// its own is handed, and where the configuration file a run reads is
// written: one per test, a subtest's apart from its parent's, made on first
// use as a t.TempDir, and named in t's world for each later call to find.
func Home(t *testing.T) string {
	t.Helper()

	named := filepath.Join(worldOf(t), "home")

	kept, err := os.ReadFile(named) //nolint:gosec // a file of the test's own world
	if err == nil {
		return string(kept)
	}

	home := t.TempDir()

	err = os.MkdirAll(filepath.Dir(named), worldDirMode)
	if err == nil {
		err = os.WriteFile(named, []byte(home), worldFileMode)
	}

	if err != nil {
		t.Fatalf("naming the home directory: %v", err)
	}

	return home
}

// homeConfig is the configuration in the home directory the layering tests
// start a repository's file over.
const homeConfig = `{"jira": {"base_url": "https://jira.example.com", "token": "jira-token-home-1234"},` +
	` "messaging": {"webhook_url": "https://hooks.slack.example/home"}}`

// markerMode is the mode of the .git directory that marks a repository's root.
const markerMode os.FileMode = 0o700

// HomeAndRepository is a home directory whose file sets a Jira with its token
// and a webhook, and beside it a directory an empty .git marks as a
// repository's root, as config.Load reads one, with nothing in it yet. git
// sees no repository there, so a test that needs one makes it with GitInit.
func HomeAndRepository(t *testing.T) Place {
	t.Helper()

	home := Home(t)
	WriteFile(t, home, homeConfig)

	repo := t.TempDir()

	err := os.Mkdir(filepath.Join(repo, ".git"), markerMode)
	if err != nil {
		t.Fatalf("making the repository marker: %v", err)
	}

	return Place{Dir: repo, Home: home}
}

// BreakFile returns a function that writes what no configuration parses over
// the file at path, for a test to call at the moment the file should stop
// parsing.
func BreakFile(t *testing.T, path string) func() {
	t.Helper()

	return func() {
		err := os.WriteFile(path, []byte("{"), config.FileMode)
		if err != nil {
			t.Errorf("breaking %s: %v", path, err)
		}
	}
}

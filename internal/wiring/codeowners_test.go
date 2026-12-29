// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// A repository's CODEOWNERS is read in the dialect of the forge its remote
// is on, which decides among other things where the file is looked for.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
)

func TestCodeOwnersAreLookedForWhereTheRemotesForgeLooks(t *testing.T) {
	// Only GitLab looks in .gitlab/, so a file there is found on GitLab
	// alone.
	cases := map[string]struct {
		remote string
		found  bool
	}{
		"on GitLab": {remote: remoteGitLab, found: true},
		"on GitHub": {remote: remoteGitHub, found: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			keepGitUntranslated(t)

			root := repository(t)

			err := os.Mkdir(filepath.Join(root, ".gitlab"), 0o750)
			if err != nil {
				t.Fatal(err)
			}

			write(t, filepath.Join(root, ".gitlab", "CODEOWNERS"), "* @acme/reviewers\n", 0o600)
			git(t, root, "add", ".gitlab/CODEOWNERS")
			git(t, root, "commit", "--quiet", "-m", "chore: name the owners")

			gitSeams := wired(t, config.Default(), withRepository(onOrigin(root, tt.remote)), nil).Git

			// Act
			file, found, err := gitSeams.CodeOwnersAt(t.Context(), "main")

			// Assert
			owners := file.OwnersOf([]string{"README.md"})
			if err != nil || found != tt.found || (len(owners.Teams) == 1) != tt.found {
				t.Errorf("CodeOwnersAt(main) = %+v, %t, %v; want found %t", owners, found, err, tt.found)
			}
		})
	}
}

func TestACodeOwnersFileLargerThanAForgeReadsIsRefusedUnread(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	root := repository(t)
	oversized := strings.Repeat("* @acme/reviewers\n", (3<<20)/len("* @acme/reviewers\n")+1)

	write(t, filepath.Join(root, "CODEOWNERS"), oversized, 0o600)
	git(t, root, "add", "CODEOWNERS")
	git(t, root, "commit", "--quiet", "-m", "chore: name the owners")

	gitSeams := wired(t, config.Default(), withRepository(onOrigin(root, remoteGitHub)), nil).Git

	// Act
	_, found, err := gitSeams.CodeOwnersAt(t.Context(), "main")

	// Assert
	if found || !errors.Is(err, gitrepo.ErrFileTooLarge) {
		t.Errorf("CodeOwnersAt(main) = %t, %v; want a file over 3 MiB refused, not read", found, err)
	}
}

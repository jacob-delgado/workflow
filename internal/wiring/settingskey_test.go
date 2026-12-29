// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// The key of the home file's section for a repository is its base remote's
// host and path, so every clone of one repository, a fork's among them,
// shares one section, however its remote is spelled.

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
)

// apiKey is the section every remote of acme/api on GitHub shares.
const apiKey config.RepoKey = "github.com/acme/api"

func TestTheSettingsKeyIsTheBaseRemotesHostAndPath(t *testing.T) {
	cases := map[string]struct {
		remotes map[string]string
		want    config.RepoKey
	}{
		"an https clone": {
			remotes: map[string]string{gitrepo.DefaultRemote: "https://github.com/acme/api.git"}, want: apiKey,
		},
		"an ssh clone": {remotes: map[string]string{gitrepo.DefaultRemote: originRemote}, want: apiKey},
		"a port and uppercase": {
			remotes: map[string]string{gitrepo.DefaultRemote: "ssh://git@GitHub.com:2222/acme/api.git"}, want: apiKey,
		},
		"a fork's clone": {
			remotes: map[string]string{
				gitrepo.DefaultRemote: "https://github.com/someone/api.git", upstreamRemote: originRemote,
			},
			want: apiKey,
		},
		"a nested GitLab group": {
			remotes: map[string]string{gitrepo.DefaultRemote: "https://gitlab.example.com/group/sub/api.git"},
			want:    "gitlab.example.com/group/sub/api",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			keepGitUntranslated(t)

			root := repository(t)
			for remote, url := range tt.remotes {
				git(t, root, "remote", "add", remote, url)
			}

			where := processEnvironment().Locate(t.Context(), root)

			// Act
			key, found := where.SettingsKey()

			// Assert
			if !found || key != tt.want {
				t.Errorf("SettingsKey = %q, %t; want %q", key, found, tt.want)
			}
		})
	}
}

func TestNoSettingsKeyForALocalRemote(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	root := repository(t)
	git(t, root, "remote", "add", gitrepo.DefaultRemote, t.TempDir())

	where := processEnvironment().Locate(t.Context(), root)

	// Act
	key, found := where.SettingsKey()

	// Assert
	if found || key != "" {
		t.Errorf("SettingsKey = %q, %t; want none for a remote on this machine", key, found)
	}
}

func TestNoSettingsKeyOutsideARepository(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	where := processEnvironment().Locate(t.Context(), t.TempDir())

	// Act
	key, found := where.SettingsKey()

	// Assert
	if found || key != "" {
		t.Errorf("SettingsKey = %q, %t; want none outside a repository", key, found)
	}
}

func TestNoSettingsKeyForARemoteNoKeyCanName(t *testing.T) {
	// Arrange
	keepGitUntranslated(t)

	root := repository(t)
	git(t, root, "remote", "add", gitrepo.DefaultRemote, "https://git_host.example.com/acme/api.git")

	where := processEnvironment().Locate(t.Context(), root)

	// Act
	key, found := where.SettingsKey()

	// Assert
	if found || key != "" {
		t.Errorf("SettingsKey = %q, %t; want none for a host no key can name", key, found)
	}
}

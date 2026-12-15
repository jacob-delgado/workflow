// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package gitrepo_test

import (
	"slices"
	"testing"

	"github.com/jacob-delgado/workflow/internal/gitrepo"
)

// readCredentialHelpers is the one read that names every credential helper
// git's configuration sets, in the order git reads them.
const readCredentialHelpers = `git -C /work config -z --get-regexp ^credential(\..+)?\.helper$`

// githubRemote is an https remote on github.com, the kind git asks a
// credential helper for.
const githubRemote = "https://github.com/owner/repo.git"

// storeHelper is git's helper that keeps passwords in a file, and
// cacheHelper the one that keeps them in memory a while.
const (
	storeHelper = "store"
	cacheHelper = "cache"
)

func TestCredentialHelpersAppliesGitsResetAndURLMatch(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		remote string
		config reply
		want   []gitrepo.CredentialHelper
	}{
		"every helper for every remote, in order": {
			remote: githubRemote,
			config: remoteConfig("credential.helper", cacheHelper, "credential.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{cacheHelper, storeHelper},
		},
		// An empty value is git's way to drop the helpers a lower file set.
		"an empty value drops the helpers before it": {
			remote: githubRemote,
			config: remoteConfig("credential.helper", storeHelper, "credential.helper", "", "credential.helper", "osxkeychain"),
			want:   []gitrepo.CredentialHelper{"osxkeychain"},
		},
		"an empty value last leaves none": {
			remote: githubRemote,
			config: remoteConfig("credential.helper", storeHelper, "credential.helper", ""),
			want:   nil,
		},
		"a helper for the remote's host joins the generic one": {
			remote: githubRemote,
			config: remoteConfig("credential.helper", cacheHelper, "credential.https://github.com.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{cacheHelper, storeHelper},
		},
		"a host is matched whatever its case": {
			remote: githubRemote,
			config: remoteConfig("credential.https://GitHub.com.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"a helper for another host is not asked": {
			remote: githubRemote,
			config: remoteConfig("credential.https://gitlab.com.helper", storeHelper),
			want:   nil,
		},
		"a helper for another scheme is not asked": {
			remote: githubRemote,
			config: remoteConfig("credential.http://github.com.helper", storeHelper),
			want:   nil,
		},
		"a helper for a path the remote's starts with": {
			remote: githubRemote,
			config: remoteConfig("credential.https://github.com/owner.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"a helper for the remote's own path": {
			remote: githubRemote,
			config: remoteConfig("credential.https://github.com/owner/repo.git.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"a helper for a path that only shares its first letters": {
			remote: githubRemote,
			config: remoteConfig("credential.https://github.com/own.helper", storeHelper),
			want:   nil,
		},
		"a helper for another path": {
			remote: githubRemote,
			config: remoteConfig("credential.https://github.com/other.helper", storeHelper),
			want:   nil,
		},
		"a section git cannot read as a URL": {
			remote: githubRemote,
			config: remoteConfig("credential.https://%zz.helper", storeHelper),
			want:   nil,
		},
		// git reads a section with no scheme as a host, for any scheme.
		"a helper for the remote's bare host": {
			remote: githubRemote,
			config: remoteConfig("credential.github.com.helper", cacheHelper),
			want:   []gitrepo.CredentialHelper{cacheHelper},
		},
		"a helper for another bare host": {
			remote: githubRemote,
			config: remoteConfig("credential.gitlab.com.helper", cacheHelper),
			want:   nil,
		},
		// git compares a bare host's path only under credential.useHttpPath.
		"a bare host with a path": {
			remote: githubRemote,
			config: remoteConfig("credential.github.com/owner.helper", cacheHelper),
			want:   nil,
		},
		"a helper for the scheme's default port": {
			remote: githubRemote,
			config: remoteConfig("credential.https://github.com:443.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"a remote at its scheme's default port": {
			remote: "https://github.com:443/owner/repo.git",
			config: remoteConfig("credential.https://github.com.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"a helper for another port": {
			remote: githubRemote,
			config: remoteConfig("credential.https://github.com:8443.helper", storeHelper),
			want:   nil,
		},
		"a plain http remote at its default port": {
			remote: "http://git.example.com:80/owner/repo.git",
			config: remoteConfig("credential.http://git.example.com.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		// A user in the section names only a remote with that user.
		"a helper for a user the remote does not name": {
			remote: githubRemote,
			config: remoteConfig("credential.https://bob@github.com.helper", storeHelper),
			want:   nil,
		},
		"a helper for the remote's user": {
			remote: "https://bob@github.com/owner/repo.git",
			config: remoteConfig(
				"credential.https://bob@github.com.helper", storeHelper, "credential.bob@github.com.helper", cacheHelper),
			want: []gitrepo.CredentialHelper{storeHelper, cacheHelper},
		},
		"a helper for another user": {
			remote: "https://alice@github.com/owner/repo.git",
			config: remoteConfig("credential.https://bob@github.com.helper", storeHelper),
			want:   nil,
		},
		"a remote's user leaves a section with none matching": {
			remote: "https://alice@github.com/owner/repo.git",
			config: remoteConfig("credential.https://github.com.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"a remote over plain http": {
			remote: "http://git.example.com/owner/repo.git",
			config: remoteConfig("credential.helper", storeHelper),
			want:   []gitrepo.CredentialHelper{storeHelper},
		},
		"no helper set": {remote: githubRemote, config: reply{err: errNoRef}, want: nil},
		"a config git cannot read": {
			remote: githubRemote, config: reply{err: errNotARepository}, want: nil,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := gitrepo.At(fakeRunner(t, map[string]reply{readCredentialHelpers: tt.config}), workDir)

			// Act
			got := repo.CredentialHelpers(t.Context(), tt.remote)

			// Assert
			if !slices.Equal(got, tt.want) {
				t.Errorf("CredentialHelpers(%q) = %q, want %q", tt.remote, got, tt.want)
			}
		})
	}
}

// git asks a credential helper only for a password over http, so a remote
// reached any other way asks none, and git's configuration is not read.
func TestCredentialHelpersAsksNoneOutsideHTTP(t *testing.T) {
	t.Parallel()

	for _, remote := range []string{
		"git@github.com:owner/repo.git",
		"ssh://git@github.com/owner/repo.git",
		"/srv/git/repo.git",
		"",
	} {
		t.Run(remote, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := gitrepo.At(fakeRunner(t, map[string]reply{}), workDir)

			// Act
			got := repo.CredentialHelpers(t.Context(), remote)

			// Assert
			if got != nil {
				t.Errorf("CredentialHelpers(%q) = %q, want none", remote, got)
			}
		})
	}
}

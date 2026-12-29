// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package gitrepo_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/codeowners"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// upstreamName is the remote a fork's clone names for the repository it was
// forked from.
const upstreamName = "upstream"

// pushedBranch is the branch the push remote cases ask about, and
// readBranchPushRemote the key git keeps its own push remote under.
const (
	pushedBranch         = "feat/token"
	readBranchPushRemote = "git -C /work config --get branch." + pushedBranch + ".pushRemote"
	readBranchRemote     = "git -C /work config --get branch." + pushedBranch + ".remote"
)

func TestPushRemoteReadsTheBranchKeyBeforeTheDefault(t *testing.T) {
	t.Parallel()

	none := reply{err: errNoRef}

	cases := map[string]struct {
		own, pushDefault, tracked reply
		want                      string
	}{
		"the branch's own push remote": {
			own: reply{out: []byte(forkRemote + "\n")}, pushDefault: reply{out: []byte("elsewhere\n")},
			tracked: none, want: forkRemote,
		},
		"the push default over the remote it tracks": {
			own: none, pushDefault: reply{out: []byte(forkRemote + "\n")},
			tracked: reply{out: []byte("elsewhere\n")}, want: forkRemote,
		},
		// git push -u fork feat records branch.feat.remote, and a plain push
		// goes there after.
		"only the remote it tracks": {
			own: none, pushDefault: none, tracked: reply{out: []byte(forkRemote + "\n")}, want: forkRemote,
		},
		"none of them": {own: none, pushDefault: none, tracked: none, want: gitrepo.DefaultRemote},
		// git switch --track main, or branch.autoSetupMerge=always, records
		// remote "." for a branch started from a local one: the repository
		// itself, which publishes nothing to the forge.
		"a local branch it tracks": {
			own: none, pushDefault: none, tracked: reply{out: []byte(".\n")}, want: gitrepo.DefaultRemote,
		},
		// git config --get answers a key set to nothing with an empty line.
		"a push remote set to nothing": {
			own: reply{out: []byte("\n")}, pushDefault: none, tracked: reply{out: []byte(forkRemote + "\n")},
			want: forkRemote,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := gitrepo.At(fakeRunner(t, map[string]reply{
				readBranchPushRemote: tt.own,
				readPushDefault:      tt.pushDefault,
				readBranchRemote:     tt.tracked,
			}), workDir)

			// Act
			got, err := repo.PushRemote(t.Context(), pushedBranch)

			// Assert
			if err != nil || got != tt.want {
				t.Errorf("PushRemote = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// A detached HEAD has no branch to keep a push remote under, so only the
// repository's default is asked; fakeRunner fails any other command.
func TestADetachedHeadAsksOnlyForThePushDefault(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := gitrepo.At(fakeRunner(t, map[string]reply{readPushDefault: {out: []byte(forkRemote + "\n")}}), workDir)

	// Act
	got, err := repo.PushRemote(t.Context(), "")

	// Assert
	if err != nil || got != forkRemote {
		t.Errorf("PushRemote of a detached HEAD = %q, %v; want %q", got, err, forkRemote)
	}
}

// readRemotes is the one read that names the repository's remotes and what gh
// marked on them.
const readRemotes = `git -C /work config -z --get-regexp ^remote\.`

// remoteConfig is git config -z's answer for records of key and value.
func remoteConfig(records ...string) reply {
	var out strings.Builder

	for index := 0; index+1 < len(records); index += 2 {
		out.WriteString(records[index] + "\n" + records[index+1] + "\x00")
	}

	return reply{out: []byte(out.String())}
}

func TestBaseRemote(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		config reply
		want   string
	}{
		"the remote gh marked as the base": {
			config: remoteConfig(
				"remote.origin.url", "git@github.com:contributor/repo.git",
				"remote.parent.url", "git@github.com:owner/repo.git",
				"remote.parent.gh-resolved", "base",
			),
			want: "parent",
		},
		"a remote named upstream": {
			config: remoteConfig(
				"remote.origin.url", "git@github.com:contributor/repo.git",
				"remote.upstream.url", "git@github.com:owner/repo.git",
			),
			want: upstreamName,
		},
		"gh's mark outranks upstream": {
			config: remoteConfig(
				"remote.upstream.url", "git@github.com:owner/repo.git",
				"remote.parent.url", "git@github.com:owner/repo.git",
				"remote.parent.gh-resolved", "base",
			),
			want: "parent",
		},
		// gh writes an OWNER/REPO resolution for a remote it did not choose as
		// the base.
		"gh's resolution of another repository": {
			config: remoteConfig(
				"remote.origin.url", "git@github.com:contributor/repo.git",
				"remote.origin.gh-resolved", "owner/repo",
			),
			want: gitrepo.DefaultRemote,
		},
		"a remote whose name holds a dot": {
			config: remoteConfig(
				"remote.my.upstream.url", "git@github.com:owner/repo.git",
				"remote.my.upstream.gh-resolved", "base",
			),
			want: "my.upstream",
		},
		"only origin": {
			config: remoteConfig("remote.origin.url", "git@github.com:owner/repo.git"),
			want:   gitrepo.DefaultRemote,
		},
		"no remote at all":         {config: reply{err: errNoRef}, want: gitrepo.DefaultRemote},
		"a config git cannot read": {config: reply{err: errNotARepository}, want: gitrepo.DefaultRemote},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := gitrepo.At(fakeRunner(t, map[string]reply{readRemotes: tt.config}), workDir)

			// Act
			got := repo.BaseRemote(t.Context())

			// Assert
			if got != tt.want {
				t.Errorf("BaseRemote = %q, want %q", got, tt.want)
			}
		})
	}
}

// forkClone is the remote configuration of a fork's clone: origin is the
// fork, upstream the repository it was forked from.
func forkClone() reply {
	return remoteConfig(
		"remote.origin.url", "git@github.com:contributor/repo.git",
		"remote.upstream.url", "git@github.com:owner/repo.git",
	)
}

func TestReadBranchReadsTheBaseOnTheBaseRemote(t *testing.T) {
	t.Parallel()

	// Arrange
	replies := with(featureBranch(), map[string]reply{
		readRemotes: forkClone(),
		"git -C /work symbolic-ref --quiet --short refs/remotes/upstream/HEAD": {out: []byte("upstream/main\n")},
		logCommits + "upstream/main..HEAD":                                     {out: []byte(firstHash + "\x00fix: one\x00")},
		baseAge + "upstream/main":                                              {out: []byte(baseUpdatedISO + "\n")},
	})

	// Act
	branch, err := gitrepo.At(fakeRunner(t, replies), workDir).ReadBranch(t.Context())

	// Assert
	if err != nil || branch.Base != "upstream/main" || branch.BaseRemote != upstreamName || len(branch.Commits) != 1 {
		t.Errorf("ReadBranch = %+v, %v; want upstream/main read on upstream", branch, err)
	}
}

func TestChangedPathsReadsTheBaseRemotesCopy(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := gitrepo.At(fakeRunner(t, map[string]reply{
		readRemotes: forkClone(),
		"git -C /work rev-parse --verify --quiet refs/remotes/upstream/main": {out: []byte("0123abcd\n")},
		"git -C /work diff --name-only -z --no-renames upstream/main...HEAD": {out: []byte(goFile + "\x00")},
	}), workDir)

	// Act
	paths, err := repo.ChangedPaths(t.Context(), "main")

	// Assert
	if err != nil || !slices.Equal(paths, []string{goFile}) {
		t.Errorf("ChangedPaths = %q, %v; want %s against upstream/main", paths, err, goFile)
	}
}

func TestCodeOwnersAtReadsTheDialectsFileAtTheBaseRemote(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := gitrepo.At(fakeRunner(t, map[string]reply{
		readRemotes: forkClone(),
		"git -C /work rev-parse --verify --quiet refs/remotes/upstream/main": {out: []byte("0123abcd\n")},
		"git -C /work rev-parse --verify --quiet upstream/main^{commit}":     {out: []byte("0123abcd\n")},
		"git -C /work cat-file -s upstream/main:.github/CODEOWNERS":          {out: []byte("15\n")},
		"git -C /work cat-file blob upstream/main:.github/CODEOWNERS":        {out: []byte("*.go @owner/go\n")},
	}), workDir)

	// Act
	file, found, err := repo.CodeOwnersAt(t.Context(), "main", codeowners.GitHub)

	// Assert
	owners := file.OwnersOf([]string{goFile})
	if err != nil || !found || !slices.Equal(owners.Teams, []string{"owner/go"}) {
		t.Errorf("CodeOwnersAt = %+v, %v, %v; want upstream/main's rules", owners, found, err)
	}
}

func TestABranchFinishesOntoItsBaseFromTheBaseRemote(t *testing.T) {
	t.Parallel()

	// Arrange
	replies := with(featureBranch(), map[string]reply{
		readRemotes: forkClone(),
		"git -C /work symbolic-ref --quiet --short refs/remotes/upstream/HEAD": {out: []byte("upstream/main\n")},
		logCommits + "upstream/main..HEAD":                                     {},
		baseAge + "upstream/main":                                              {},
	})

	// Act
	branch, err := gitrepo.At(fakeRunner(t, replies), workDir).ReadBranch(t.Context())

	// Assert
	want := gitrepo.Finishing{Branch: "fix/PROJ-412-token-redaction", Base: localMain, Remote: upstreamName}
	if err != nil || branch.Finishing() != want {
		t.Errorf("Finishing = %+v, %v; want %+v", branch.Finishing(), err, want)
	}
}

func TestDescribeReadsTheBaseRemoteOfAForksClone(t *testing.T) {
	t.Parallel()

	// Arrange
	replies := with(onABranch(), map[string]reply{
		readRemotes:                            forkClone(),
		"git -C /work remote get-url upstream": {out: []byte("git@github.com:owner/repo.git\n")},
	})

	// Act
	repo, err := gitrepo.At(fakeRunner(t, replies), workDir).Describe(t.Context())

	// Assert
	want := gitrepo.Remote{Name: upstreamName, URL: "git@github.com:owner/repo.git"}
	if err != nil || repo.Base != want || repo.Origin != originURL {
		t.Errorf("Describe = %+v, %v; want origin kept and the base %+v", repo, err, want)
	}
}

// errConfigStalled is a config read the quick-read bound gave up on, the way
// git on a dead network mount ends.
var errConfigStalled = fmt.Errorf("git: %w after 30s", proc.ErrTimedOut)

// A push remote git could not read is not guessed: a guess decides whether the
// branch reads as pushed, and so whether the loop pushes it, and where to.
func TestABranchWhosePushRemoteCannotBeReadIsNotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	replies := with(featureBranch(), map[string]reply{featurePushRemote: {err: errConfigStalled}})

	// Act
	branch, err := gitrepo.At(fakeRunner(t, replies), workDir).ReadBranch(t.Context())

	// Assert
	if !errors.Is(err, proc.ErrTimedOut) {
		t.Errorf("ReadBranch = %+v, %v; want the stalled push remote read as the failure", branch, err)
	}
}

// errConfigUnparsable is git refusing a configuration it cannot parse, which
// it exits 3 for, not the 1 that says a key is unset.
var errConfigUnparsable = &proc.ExitError{Program: gitProgram, Code: 3, Stderr: "fatal: bad config line 4"}

func TestAPushRemoteGitCouldNotReadIsAnError(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := gitrepo.At(fakeRunner(t, map[string]reply{readBranchPushRemote: {err: errConfigUnparsable}}), workDir)

	// Act
	got, err := repo.PushRemote(t.Context(), pushedBranch)

	// Assert
	if !errors.Is(err, errConfigUnparsable) || got != "" {
		t.Errorf("PushRemote = %q, %v; want git's failure and no remote guessed", got, err)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// httpsRemote is a remote git asks a credential helper for its password.
const httpsRemote = "https://github.com/owner/repo.git"

// plaintextStore is the row of git's store helper.
const plaintextStore = "store keeps git's passwords in plaintext, in ~/.git-credentials by default"

// helpedRepository is a repository whose origin is remote, and whose own
// configuration sets each of helpers as a credential.helper, in order.
func helpedRepository(t *testing.T, remote string, helpers ...string) string {
	t.Helper()

	repo := clitest.RepoWithRemote(t, remote)
	for _, helper := range helpers {
		clitest.Git(t, repo, "config", "--add", "credential.helper", helper)
	}

	return repo
}

// doctorOn is what doctor prints in repo on platform, with no configuration
// to read.
func doctorOn(t *testing.T, repo string, platform keychain.Platform, args ...string) string {
	t.Helper()

	printed, _ := clitest.RunStreamsAt(t, clitest.Place{Dir: repo, Home: clitest.Home(t), Keychain: platform},
		clitest.UnusedPrompt(t), append([]string{doctorCommand}, args...)...)

	return printed.Stdout
}

// helperRows are the values of each Git helper row doctor printed, in order.
func helperRows(output string) []string {
	var rows []string

	for line := range strings.SplitSeq(output, "\n") {
		if value, found := strings.CutPrefix(line, "Git helper:"); found {
			rows = append(rows, strings.TrimSpace(value))
		}
	}

	return rows
}

func TestDoctorWarnsOfStoreForAnHTTPSRemote(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, httpsRemote, "store")

	// Act
	output := doctorOn(t, repo, macOS(t))

	// Assert
	if rows := helperRows(output); !slices.Equal(rows, []string{plaintextStore}) {
		t.Errorf("Git helper rows = %q, want %q\n%s", rows, plaintextStore, output)
	}

	advice := "Keep git's passwords in the macOS keychain: set credential.helper to osxkeychain, " +
		"and remove each helper warned of above."
	if !strings.Contains(output, advice) {
		t.Errorf("doctor does not say how to keep git's passwords in the keychain:\n%s", output)
	}
}

func TestDoctorAcceptsOsxkeychainOnMacOS(t *testing.T) {
	t.Parallel()

	// Git Credential Manager keeps them in the macOS keychain too.
	for _, helper := range []string{"osxkeychain", "manager", "manager-core", "/usr/local/bin/git-credential-manager"} {
		t.Run(helper, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := helpedRepository(t, httpsRemote, helper)

			// Act
			output := doctorOn(t, repo, macOS(t))

			// Assert
			want := helperRows("Git helper: " + strings.TrimPrefix(helper, "/usr/local/bin/git-credential-") +
				" (keeps git's passwords in the keychain)")
			if rows := helperRows(output); !slices.Equal(rows, want) || strings.Contains(output, "Keep git's passwords") {
				t.Errorf("Git helper rows = %q, want %q and no advice\n%s", rows, want, output)
			}
		})
	}
}

func TestDoctorAcceptsLibsecretOnLinux(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, httpsRemote, "/usr/share/doc/git/contrib/credential/libsecret/git-credential-libsecret")

	// Act
	output := doctorOn(t, repo, linuxWith(nil, false))

	// Assert
	want := []string{"libsecret (keeps git's passwords in the keychain)"}
	if rows := helperRows(output); !slices.Equal(rows, want) || strings.Contains(output, "Keep git's passwords") {
		t.Errorf("Git helper rows = %q, want %q and no advice\n%s", rows, want, output)
	}
}

// Each system's keychain is its own: a Mac's helper, and Git Credential
// Manager, keep nothing in a Linux's Secret Service as workflow reaches it.
func TestDoctorWarnsOfAMacHelperOnLinux(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, httpsRemote, "osxkeychain", "manager")

	// Act
	output := doctorOn(t, repo, linuxWith(nil, false))

	// Assert
	want := []string{
		"osxkeychain keeps git's passwords outside the Secret Service",
		"manager keeps git's passwords outside the Secret Service",
	}
	if rows := helperRows(output); !slices.Equal(rows, want) {
		t.Errorf("Git helper rows = %q, want %q\n%s", rows, want, output)
	}

	if !strings.Contains(output, "Keep git's passwords in the Secret Service: set credential.helper to libsecret") {
		t.Errorf("doctor does not say how to keep git's passwords in the Secret Service:\n%s", output)
	}
}

// A helper's arguments, and a shell command whole, can carry a password of
// their own, and doctor's output is what a bug report pastes.
func TestDoctorNamesAHelperByItsProgramAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, httpsRemote,
		"cache --timeout s3cret-argument", "!f() { echo password=s3cret-shell; }; f")

	// Act
	output := doctorOn(t, repo, macOS(t))

	// Assert
	want := []string{
		"cache keeps git's passwords outside the macOS keychain",
		"a shell command keeps git's passwords outside the macOS keychain",
	}
	if rows := helperRows(output); !slices.Equal(rows, want) || strings.Contains(output, "s3cret") {
		t.Errorf("Git helper rows = %q, want %q and nothing of their arguments\n%s", rows, want, output)
	}
}

func TestDoctorChecksNoHelperForSSH(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, "git@github.com:owner/repo.git", "store")

	// Act
	output := doctorOn(t, repo, macOS(t))

	// Assert
	if rows := helperRows(output); rows != nil || strings.Contains(output, "Keep git's passwords") {
		t.Errorf("doctor checked git's helper for an SSH remote: %q\n%s", rows, output)
	}
}

// workflow reaches no keychain on any system but macOS and Linux, so there is
// none there for git to keep its passwords in either.
func TestDoctorChecksNoHelperWhereNoKeychainIsOffered(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, httpsRemote, "store")

	// Act
	output := doctorOn(t, repo, keychain.Platform{GOOS: "windows"})

	// Assert
	if rows := helperRows(output); rows != nil {
		t.Errorf("doctor checked git's helper where no keychain is offered: %q\n%s", rows, output)
	}
}

func TestDoctorJSONCarriesTheHelperWarning(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := helpedRepository(t, httpsRemote, "osxkeychain", "store")

	// Act
	output := doctorOn(t, repo, macOS(t), "--json")

	// Assert
	repository, _ := decodeReport(t, output)["repository"].(map[string]any)
	want := asData(t, `[{"helper": "osxkeychain", "keychain": true},
		{"helper": "store", "keychain": false, "warning": "`+plaintextStore+`"}]`)

	if got := repository["credential_helpers"]; !reflect.DeepEqual(got, want) {
		t.Errorf("repository.credential_helpers = %v, want %v\n%s", got, want, output)
	}
}

// git asks a helper set for the remote's host alone, with no scheme, as it
// asks one set for its URL.
func TestDoctorWarnsOfStoreSetForTheRemotesHost(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.RepoWithRemote(t, httpsRemote)
	clitest.Git(t, repo, "config", "credential.github.com.helper", "store")

	// Act
	output := doctorOn(t, repo, macOS(t))

	// Assert
	if rows := helperRows(output); !slices.Equal(rows, []string{plaintextStore}) {
		t.Errorf("Git helper rows = %q, want %q\n%s", rows, plaintextStore, output)
	}
}

// git runs a helper through the shell, so a path with a space in it is
// quoted, and the program is the quoted word.
func TestDoctorNamesAQuotedHelperByItsProgram(t *testing.T) {
	t.Parallel()

	for _, helper := range []string{
		`"/opt/My Tools/git-credential-osxkeychain" --token s3cret`,
		`'/opt/My Tools/git-credential-osxkeychain' --token s3cret`,
		"/opt/tools/git-credential-osxkeychain\t--token s3cret",
	} {
		t.Run(helper, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := helpedRepository(t, httpsRemote, helper)

			// Act
			output := doctorOn(t, repo, macOS(t))

			// Assert
			want := []string{"osxkeychain (keeps git's passwords in the keychain)"}
			if rows := helperRows(output); !slices.Equal(rows, want) || strings.Contains(output, "s3cret") {
				t.Errorf("Git helper rows = %q, want %q and nothing of its arguments\n%s", rows, want, output)
			}
		})
	}
}

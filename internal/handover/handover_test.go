// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package handover_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/handover"
)

// handed is the agent session the files here hand over.
func handed() handover.File {
	return handover.File{
		ID: "ABCDEFGHJK", Name: "claude", Tier: "notify",
		Expires: time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC),
		URL:     "http://127.0.0.1:13579", Token: "AGENTTOKEN234567",
	}
}

// ownerOnly is the permission bits no one but the owner holds: none of the
// group's or anyone else's.
const ownerOnly fs.FileMode = 0o077

func TestAHandedOverFileIsItsOwnersAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := filepath.Join(t.TempDir(), "workflow")

	// Act
	path, err := handover.Write(dir, handed())
	// Assert
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	for _, each := range []string{dir, path} {
		if mode := modeOf(t, each); mode&ownerOnly != 0 {
			t.Errorf("%s: mode %v, want its owner's alone", each, mode)
		}
	}
}

// modeOf is the permission bits of path, failing the test where it cannot
// be read.
func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return info.Mode().Perm()
}

func TestAHandedOverFileCarriesWhatAnAgentNeedsToReachTheAPI(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	// Act
	path, err := handover.Write(dir, handed())
	// Assert
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading it back: %v", err)
	}

	var read handover.File

	err = json.Unmarshal(written, &read)
	if err != nil || read != handed() {
		t.Errorf("read back %+v (%v), want %+v", read, err, handed())
	}
}

func TestAHandedOverDirectoryIsNarrowedToItsOwner(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	err := os.Chmod(dir, 0o755)
	if err != nil {
		t.Fatalf("widening: %v", err)
	}

	// Act
	_, err = handover.Write(dir, handed())

	// Assert
	if mode := modeOf(t, dir); err != nil || mode&ownerOnly != 0 {
		t.Errorf("mode %v (%v), want the directory its owner's alone", mode, err)
	}
}

func TestASecondFileOfTheSameSessionIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	_, err := handover.Write(dir, handed())
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	// Act
	_, err = handover.Write(dir, handed())

	// Assert
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("err = %v, want the file there refused rather than written over", err)
	}
}

func TestRemovingTakesTheFileAway(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	path, err := handover.Write(dir, handed())
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	// Act
	err = handover.Remove(dir, handed().ID)

	// Assert
	_, statErr := os.Stat(path)
	if err != nil || !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("remove: %v; the file: %v, want it gone", err, statErr)
	}
}

func TestRemovingAFileAlreadyGoneIsNoFailure(t *testing.T) {
	t.Parallel()

	// Act
	err := handover.Remove(t.TempDir(), handed().ID)
	// Assert
	if err != nil {
		t.Errorf("err = %v, want none: there is nothing left to take away", err)
	}
}

func TestAFileThatCannotBeRemovedSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	inTheWay := filepath.Join(dir, "agent-"+handed().ID+".json")

	err := os.MkdirAll(filepath.Join(inTheWay, "held"), 0o700)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	// Act
	err = handover.Remove(dir, handed().ID)

	// Assert
	if err == nil {
		t.Error("removing a directory that holds something succeeded, want it refused")
	}
}

func TestAFileThatCannotBeWrittenSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	blocked := filepath.Join(t.TempDir(), "a-file")

	err := os.WriteFile(blocked, nil, 0o600)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	// Act
	_, err = handover.Write(filepath.Join(blocked, "workflow"), handed())

	// Assert
	if err == nil {
		t.Error("writing under a file succeeded, want it refused")
	}
}

func TestADirectoryOthersMayWriteIsNotHandedOverIn(t *testing.T) {
	t.Parallel()

	// Arrange
	shared := t.TempDir()

	err := os.Chmod(shared, 0o777)
	if err != nil {
		t.Fatalf("widening: %v", err)
	}

	dir := filepath.Join(shared, "workflow")

	// Act
	_, err = handover.Write(dir, handed())

	// Assert
	_, statErr := os.Stat(dir)
	if !errors.Is(err, handover.ErrUntrustedDir) || !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("err = %v, and the directory: %v; want ErrUntrustedDir and nothing made", err, statErr)
	}
}

func TestADirectoryAnotherUserOwnsIsNotHandedOverIn(t *testing.T) {
	t.Parallel()

	// Arrange
	others := anotherUsersDir(t)

	// Act
	_, err := handover.Write(filepath.Join(others, "workflow-never-made"), handed())

	// Assert
	if !errors.Is(err, handover.ErrUntrustedDir) {
		t.Errorf("err = %v, want ErrUntrustedDir", err)
	}
}

// anotherUsersDir is a directory another user owns: the file system's root,
// or, for a test running as root, which owns that, a directory it gives
// away to nobody.
func anotherUsersDir(t *testing.T) string {
	t.Helper()

	if os.Geteuid() != 0 {
		return "/"
	}

	const nobody = 65534

	dir := t.TempDir()

	err := os.Chown(dir, nobody, nobody)
	if err != nil {
		t.Fatalf("giving the directory away: %v", err)
	}

	return dir
}

func TestALinkInPlaceOfTheDirectoryIsNotFollowed(t *testing.T) {
	t.Parallel()

	// Arrange
	elsewhere := t.TempDir()

	err := os.Chmod(elsewhere, 0o755)
	if err != nil {
		t.Fatalf("widening: %v", err)
	}

	dir := filepath.Join(t.TempDir(), "workflow")

	err = os.Symlink(elsewhere, dir)
	if err != nil {
		t.Fatalf("linking: %v", err)
	}

	// Act
	_, err = handover.Write(dir, handed())

	// Assert
	entries, readErr := os.ReadDir(elsewhere)
	if !errors.Is(err, handover.ErrUntrustedDir) || readErr != nil || len(entries) != 0 ||
		modeOf(t, elsewhere) != 0o755 {
		t.Errorf("err = %v, and the link's target holds %d (%v) at %v; want ErrUntrustedDir and it untouched",
			err, len(entries), readErr, modeOf(t, elsewhere))
	}
}

func TestADirectoryInNoneThereIsNotMade(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := filepath.Join(t.TempDir(), "gone", "workflow")

	// Act
	_, err := handover.Write(dir, handed())

	// Assert
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want the runtime directory missing rather than made", err)
	}
}

func TestAFileInPlaceOfTheDirectoryIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	inTheWay := filepath.Join(t.TempDir(), "workflow")

	err := os.WriteFile(inTheWay, nil, 0o600)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	// Act
	_, err = handover.Write(inTheWay, handed())

	// Assert
	if err == nil {
		t.Error("writing into a file succeeded, want it refused")
	}
}

func TestDirOnEachPlatform(t *testing.T) {
	t.Parallel()

	const (
		home  = "/home/me"
		linux = "linux"
	)

	cases := map[string]struct {
		goos, home string
		env        map[string]string
		want       string
		err        error
	}{
		"macOS keeps it beside the store": {
			goos: "darwin", home: "/Users/me", want: "/Users/me/Library/Application Support/workflow",
		},
		"macOS with no home has none": {goos: "darwin", err: handover.ErrNoDir},
		"Linux keeps it in the runtime directory": {
			goos: linux, home: home, env: map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"},
			want: "/run/user/1000/workflow",
		},
		"Linux with no runtime directory has none": {goos: linux, home: home, err: handover.ErrNoDir},
		"Linux with a relative runtime directory has none": {
			goos: linux, home: home, env: map[string]string{"XDG_RUNTIME_DIR": "run"}, err: handover.ErrNoDir,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			lookup := func(key string) (string, bool) {
				value, ok := tt.env[key]

				return value, ok
			}

			// Act
			dir, err := handover.Dir(tt.goos, tt.home, lookup)

			// Assert
			if dir != tt.want || !errors.Is(err, tt.err) {
				t.Errorf("Dir = %q, %v; want %q, %v", dir, err, tt.want, tt.err)
			}
		})
	}
}

func TestASocketGoesInADirectoryItsOwnersAloneNamedForItsPort(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := filepath.Join(t.TempDir(), "workflow")

	// Act
	socket, err := handover.Socket(dir, 13579)

	// Assert
	if err != nil || socket != filepath.Join(dir, "web-13579.sock") {
		t.Fatalf("Socket = %q, %v; want web-13579.sock in %s", socket, err, dir)
	}

	if mode := modeOf(t, dir); mode&ownerOnly != 0 {
		t.Errorf("the directory's mode is %v, want its owner's alone", mode)
	}
}

func TestASocketAnEarlierRunLeftIsTakenAway(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	left := filepath.Join(dir, "web-13579.sock")

	err := os.WriteFile(left, nil, 0o600)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	// Act
	_, err = handover.Socket(dir, 13579)

	// Assert
	_, statErr := os.Stat(left)
	if err != nil || !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("Socket: %v; what was left: %v, want it gone", err, statErr)
	}
}

func TestASocketThatCannotBeClearedSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	err := os.MkdirAll(filepath.Join(dir, "web-13579.sock", "held"), 0o700)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	// Act
	_, err = handover.Socket(dir, 13579)

	// Assert
	if err == nil {
		t.Error("a socket path holding a directory was cleared, want it refused")
	}
}

func TestASocketWhereNoDirectoryCanBeMadeSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	blocked := filepath.Join(t.TempDir(), "a-file")

	err := os.WriteFile(blocked, nil, 0o600)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	// Act
	_, err = handover.Socket(filepath.Join(blocked, "workflow"), 13579)

	// Assert
	if err == nil {
		t.Error("a socket under a file was placed, want it refused")
	}
}

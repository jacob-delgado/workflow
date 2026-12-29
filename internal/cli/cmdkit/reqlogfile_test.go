// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// nobody is a user id no test runs as, which a file is given to stand for
// one another user made.
const nobody = 65534

func TestARequestLogIsNeverOpenedThroughALink(t *testing.T) {
	t.Parallel()

	// Arrange
	env, dir := inATempDir(t)
	target := filepath.Join(dir, "elsewhere")

	err := os.WriteFile(target, []byte("theirs\n"), 0o600)
	if err == nil {
		err = os.Symlink(target, filepath.Join(dir, "requests.log"))
	}

	if err != nil {
		t.Fatalf("making the link: %v", err)
	}

	var opened bool

	// Act
	_, err = runTree(t, requestLogRoot(env, &opened), "--request-log", "requests.log", probeCommand)

	// Assert
	kept, readErr := os.ReadFile(target)
	if err == nil || !strings.Contains(err.Error(), "request log") || readErr != nil || string(kept) != "theirs\n" {
		t.Errorf("--request-log through a link = %v, its target %q; want it refused, naming the request log, "+
			"and the target as it was", err, kept)
	}
}

func TestARequestLogOfYourOwnIsAppendedToAndKeptToYou(t *testing.T) {
	t.Parallel()

	// Arrange
	env, dir := inATempDir(t)
	path := filepath.Join(dir, "requests.log")

	err := os.WriteFile(path, []byte("before\n"), 0o600)
	if err == nil {
		err = os.Chmod(path, 0o644)
	}

	if err != nil {
		t.Fatalf("making the log: %v", err)
	}

	var opened bool

	// Act
	_, err = runTree(t, requestLogRoot(env, &opened), "--request-log", path, probeCommand)

	// Assert
	info, statErr := os.Stat(path)
	kept, readErr := os.ReadFile(path)

	if err != nil || statErr != nil || readErr != nil || info.Mode().Perm() != 0o600 ||
		!strings.HasPrefix(string(kept), "before\n") {
		t.Errorf("--request-log of your own = %v, file %v %q (%v, %v); want it kept, appended to, and 0600",
			err, info, kept, statErr, readErr)
	}
}

func TestARequestLogOthersMayWriteIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	env, dir := inATempDir(t)
	path := filepath.Join(dir, "requests.log")

	err := os.WriteFile(path, nil, 0o600)
	if err == nil {
		err = os.Chmod(path, 0o666)
	}

	if err != nil {
		t.Fatalf("making a log others may write: %v", err)
	}

	var opened bool

	// Act
	_, err = runTree(t, requestLogRoot(env, &opened), "--request-log", path, probeCommand)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "lets others write it") {
		t.Errorf("--request-log of a file others may write = %v, want it refused, saying so", err)
	}
}

func TestARequestLogAnotherUserMadeIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	if os.Geteuid() != 0 {
		t.Skip("only root can give a file to another user")
	}

	env, dir := inATempDir(t)
	path := filepath.Join(dir, "requests.log")

	err := os.WriteFile(path, nil, 0o666)
	if err == nil {
		err = os.Chown(path, nobody, nobody)
	}

	if err != nil {
		t.Fatalf("making another user's log: %v", err)
	}

	var opened bool

	// Act
	_, err = runTree(t, requestLogRoot(env, &opened), "--request-log", path, probeCommand)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "request log") {
		t.Errorf("--request-log of another user's file = %v, want it refused, naming the request log", err)
	}
}

func TestARequestLogThatIsNeitherAFileNorADeviceIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	env, dir := inATempDir(t)
	path := filepath.Join(dir, "requests.log")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Fatalf("making a named pipe: %v", err)
	}

	// A reader, so the log's open for writing does not wait for one.
	reader, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("opening the pipe to read: %v", err)
	}

	t.Cleanup(func() { _ = reader.Close() })

	var opened bool

	// Act
	_, err = runTree(t, requestLogRoot(env, &opened), "--request-log", path, probeCommand)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "not a file of your own") {
		t.Errorf("--request-log of a named pipe = %v, want it refused as no file of your own", err)
	}
}

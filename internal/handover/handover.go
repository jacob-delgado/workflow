// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package handover writes the file an agent session is handed over in: what
// a program needs to reach `workflow --web` as that session, its token among
// them, in a file only its owner can read, so the token reaches the program
// it is handed to through the file system's own permissions and never
// through an answer, a log or a page. The owner's session never goes in one.
package handover

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/jacob-delgado/workflow/internal/fileowner"
)

// ErrNoDir is a machine with no directory to hand a file over or make the
// socket in: a Mac with no home, or a Linux session with no runtime
// directory.
var ErrNoDir = errors.New(
	"there is no directory only you can open for an agent session's file or the socket: " +
		"on Linux, $XDG_RUNTIME_DIR names no directory; on macOS, no home directory is set")

// ErrUntrustedDir is a directory to hand over in that is not its user's
// alone: one another user owns, one others may write, or a link in place of
// one, which another user could point at a directory of their own.
var ErrUntrustedDir = errors.New("the directory for agent sessions' files and the socket is not yours alone")

// The modes of what is handed over: a directory and files only their owner
// can open.
const (
	dirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
)

// darwin is the platform runtime.GOOS names macOS.
const darwin = "darwin"

// File is what an agent session is handed over with: what it is, and how to
// reach the API as it. Token is a secret, which goes nowhere but the file.
type File struct {
	// ID names the session; its owner revokes it by it.
	ID string `json:"id"`
	// Name is what its owner called it.
	Name string `json:"name"`
	// Tier is the highest tier of write it may make: read, local or notify.
	Tier string `json:"tier"`
	// Expires is when it ends, unless it is revoked or the run stops first.
	Expires time.Time `json:"expires"`
	// URL is where the API is served, which a request's path follows.
	URL string `json:"url"`
	// Socket is the Unix socket the API is served on too, where it is: a
	// request there names any address, and sends Host: localhost.
	Socket string `json:"socket,omitempty"`
	// Token is presented on every request as Authorization: Bearer <token>.
	Token string `json:"token"`
}

// Dir is the directory a platform, home and environment hand agent sessions
// over in, taken as arguments so both platforms' are exercised from one
// machine: ~/Library/Application Support/workflow on macOS, beside the
// store, and $XDG_RUNTIME_DIR/workflow elsewhere, the login's own
// directory, which only its user can open and which ends with the login.
// A runtime directory that is not an absolute path is none, as the XDG
// specification says.
func Dir(goos, home string, lookupEnv func(string) (string, bool)) (string, error) {
	if goos == darwin {
		if home == "" {
			return "", ErrNoDir
		}

		return filepath.Join(home, "Library", "Application Support", "workflow"), nil
	}

	runtimeDir, ok := lookupEnv("XDG_RUNTIME_DIR")
	if !ok || !path.IsAbs(runtimeDir) {
		return "", ErrNoDir
	}

	return filepath.Join(runtimeDir, "workflow"), nil
}

// Write hands file over in dir, made its owner's alone if it was not, and
// answers the file's path. It never writes over a file there, so a file it
// answers holds what it wrote.
func Write(dir string, file File) (string, error) {
	err := ownersDir(dir)
	if err != nil {
		return "", err
	}

	content, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return "", fmt.Errorf("writing the agent session's file: %w", err)
	}

	handed := pathOf(dir, file.ID)

	err = writeNew(handed, append(content, '\n'))
	if err != nil {
		return "", err
	}

	return handed, nil
}

// Remove takes the file of the agent session id away from dir. A file
// already gone is no failure: nothing is left to take away.
func Remove(dir, id string) error {
	err := os.Remove(pathOf(dir, id))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the agent session's file: %w", err)
	}

	return nil
}

// Socket is where the run serving port makes its Unix socket in dir, made
// its owner's alone if it was not, and with any socket an earlier run on the
// same port left there taken away: the caller holds port, so no run serving
// now made it.
func Socket(dir string, port int) (string, error) {
	err := ownersDir(dir)
	if err != nil {
		return "", err
	}

	socket := filepath.Join(dir, fmt.Sprintf("web-%d.sock", port))

	err = os.Remove(socket)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("taking away the socket an earlier run left: %w", err)
	}

	return socket, nil
}

// pathOf is where the file of the agent session id is in dir.
func pathOf(dir, id string) string {
	return filepath.Join(dir, "agent-"+id+".json")
}

// ownersDir makes dir, and narrows one already there, to its owner alone,
// in a directory only its user may write, as the runtime directory the XDG
// specification describes is: what another user could change there, they
// could point at a file or a socket of their own.
func ownersDir(dir string) error {
	err := refuseUntrusted(filepath.Dir(dir), os.Stat)
	if err != nil {
		return err
	}

	err = os.MkdirAll(dir, dirMode)
	if err != nil {
		return fmt.Errorf("making the directory agent sessions are handed over in: %w", err)
	}

	err = refuseUntrusted(dir, os.Lstat)
	if err != nil {
		return err
	}

	// MkdirAll leaves a directory that already exists at its own mode.
	err = os.Chmod(dir, dirMode)
	if err != nil {
		return fmt.Errorf("narrowing the directory agent sessions are handed over in: %w", err)
	}

	return nil
}

// sharedWrite is the permission bits that let a directory's group, or
// anyone else, change what it holds.
const sharedWrite fs.FileMode = 0o022

// refuseUntrusted refuses the directory at path, as stat describes it,
// unless it is a directory its user owns and no one else may write: one
// stat says is a link, as os.Lstat does, is refused too.
func refuseUntrusted(path string, stat func(string) (fs.FileInfo, error)) error {
	info, err := stat(path)
	if err != nil {
		return fmt.Errorf("reading the directory agent sessions are handed over in: %w", err)
	}

	// A file the system describes always names its owner: an unknown one,
	// user 0, is another user's unless this is root.
	owner, _ := fileowner.Of(info)

	switch {
	case !info.IsDir():
		return fmt.Errorf("%s: %w: it is not a directory", path, ErrUntrustedDir)
	case owner.User != os.Geteuid():
		return fmt.Errorf("%s: %w: another user owns it", path, ErrUntrustedDir)
	case info.Mode().Perm()&sharedWrite != 0:
		return fmt.Errorf("%s: %w: its mode, %#o, lets others write it", path, ErrUntrustedDir, info.Mode().Perm())
	}

	return nil
}

// writeNew writes content to a new file at path, its owner's alone from the
// moment it exists, refusing one already there.
func writeNew(path string, content []byte) error {
	file, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return fmt.Errorf("writing the agent session's file: %w", err)
	}

	_, err = file.Write(content)

	err = errors.Join(err, file.Close())
	if err != nil {
		return fmt.Errorf("writing the agent session's file: %w", err)
	}

	return nil
}

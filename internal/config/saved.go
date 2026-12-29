// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Saved is a write a save made, with what its file held before, so the write
// can be taken back: by a Settings save whose keychain or Slack then refuses,
// and by a first run whose keychain refuses the token the file reads.
type Saved struct {
	path   string
	before stored
	at     Revision
}

// Revision is the revision of the file the write left.
func (s Saved) Revision() Revision {
	return s.at
}

// TakeBack takes the write back, while the file is still at the revision it
// left: the file holds what it held before again, written as every
// save writes, at FileMode and owned by the user running this, or, where there
// was no file, the one the write made goes from where the write followed its
// links to. A file changed since is left as it is, refused with
// ErrChangedOnDisk. It holds locks from the revision check through the write,
// as the save did.
func (s Saved) TakeBack(locks SaveLocks) error {
	unlock, err := locks.Hold(s.path)
	if err != nil {
		return fmt.Errorf("taking the write back: %w", err)
	}
	defer unlock()

	now, err := RevisionOf(s.path)
	if err != nil || now != s.at {
		return fmt.Errorf("taking the write back: %s: %w", s.path, ErrChangedOnDisk)
	}

	if s.before.exists {
		return writePrivate(s.path, s.before.contents)
	}

	made, err := filepath.EvalSymlinks(s.path)

	return errors.Join(err, os.Remove(made))
}

// ReplaceFile writes cfg to a file of its own at path, at FileMode, replacing
// whatever is there, or the file a link there points at, and returns the write
// with what that file held before, so the write can be taken back. The new
// file is made in the directory of the file it replaces, so that directory
// must be writable too. It holds the file's save lock from its read through
// the rename, so a save another workflow makes meanwhile is waited for, as
// every save is.
func ReplaceFile(locks SaveLocks, path string, cfg Config) (Saved, error) {
	unlock, err := locks.Hold(path)
	if err != nil {
		return Saved{}, err
	}
	defer unlock()

	before, err := readAsFound(path)
	if err != nil {
		return Saved{}, err
	}

	err = writeConfig(path, indented(cfg))
	if err != nil {
		return Saved{}, fmt.Errorf("writing %s: %w", path, err)
	}

	at, err := RevisionOf(path)

	return Saved{path: path, before: before, at: at}, err
}

// readAsFound is the file at path as it is, through its links, whoever could
// have written it, since a file replaced is given back as it was; a file not
// there is a file that does not exist.
func readAsFound(path string) (stored, error) {
	//nolint:gosec // the path is the user's own config file, by design
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return stored{path: path}, nil
	}

	if err != nil {
		return stored{}, fmt.Errorf("reading %s: %w", path, err)
	}

	return stored{path: path, contents: contents, exists: true}, nil
}

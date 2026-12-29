// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/jacob-delgado/workflow/internal/fileowner"
)

// ErrUntrustedFile is a configuration file someone other than the user could
// have written: one another user owns, or one others may write.
var ErrUntrustedFile = errors.New("someone other than you could have written this configuration file")

// The permission bits that let a file's group, and everyone else, write it.
const (
	groupWritable  os.FileMode = 0o020
	othersWritable os.FileMode = 0o002
)

// RefuseUntrusted refuses a file someone other than the user could have
// written, a configuration file of workflow's or of another program's it
// reads: one another user owns, one others may write, or one a group may
// write that is not its owner's own. A system that gives each user a group of
// their own gives it the user's id and no other member, and its umask of 002
// leaves every file the user makes writable by that group alone. A file info
// that names no owner, as one not read from the file system, is refused
// nothing.
func RefuseUntrusted(info fs.FileInfo) error {
	owner, known := fileowner.Of(info)
	mode := info.Mode().Perm()

	switch {
	case !known:
		return nil
	case owner.User != os.Geteuid():
		return fmt.Errorf("%w: another user owns it", ErrUntrustedFile)
	case mode&othersWritable != 0, mode&groupWritable != 0 && owner.Group != owner.User:
		return fmt.Errorf("%w: its mode, %#o, lets others write it; run chmod go-w on it", ErrUntrustedFile, mode)
	}

	return nil
}

// secretField is one credential of a configuration, by its path in the file.
type secretField struct {
	path  string
	value func(Config) Secret
}

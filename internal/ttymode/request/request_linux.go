// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package request names the requests each system reads and sets a
// terminal's mode with, which golang.org/x/sys/unix names for one system
// alone. It holds the names alone, one file per system, in a package of its
// own: gobco reads every file of a package together, whatever its build
// tags, so a package that measured its conditions could name only one
// system's. internal/ttymode, which holds the terminal in a prompt's mode,
// reads them here.
package request

import "golang.org/x/sys/unix"

// The requests Linux reads and sets a terminal's mode with. TCSETS changes
// it at once, as x/term does, without discarding what was typed ahead.
const (
	GetMode = unix.TCGETS
	SetMode = unix.TCSETS
)

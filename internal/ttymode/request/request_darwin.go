// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package request

import "golang.org/x/sys/unix"

// The requests macOS reads and sets a terminal's mode with. TIOCSETA changes
// it at once, as x/term does, without discarding what was typed ahead.
const (
	GetMode = unix.TIOCGETA
	SetMode = unix.TIOCSETA
)

// Off is the byte that, set as one of the terminal's keys, turns that key
// off: _POSIX_VDISABLE, which macOS spells as 0xff.
const Off = 0xff

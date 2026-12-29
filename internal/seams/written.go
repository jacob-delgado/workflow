// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package seams

import "github.com/jacob-delgado/workflow/internal/tier"

// Written is a write a surface made, as the audit records it once it
// returned: the surface it was made on, who asked there, the write by the
// name internal/tier gives it, a credential-free identifier of what it was
// made to, such as an issue key, and how it went.
type Written struct {
	Surface Surface
	Actor   string
	Write   tier.Write
	Subject string
	Outcome Outcome
}

// Surface is where a write recorded was made.
type Surface string

// The surfaces whose writes are recorded. The terminal interface's are not:
// they are the person at the keyboard's own.
const (
	OnCommandLine Surface = "cli"
	OnWeb         Surface = "web"
	OverMCP       Surface = "mcp"
)

// Outcome is how a write recorded went.
type Outcome string

// The outcomes a write is recorded with: done, failed as it ran, or refused
// before it ran.
const (
	WriteDone    Outcome = "done"
	WriteFailed  Outcome = "failed"
	WriteRefused Outcome = "refused"
)

// OutcomeOf is how a write that returned err went: done when err is nil,
// failed otherwise.
func OutcomeOf(err error) Outcome {
	if err != nil {
		return WriteFailed
	}

	return WriteDone
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tier

import (
	"errors"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/convention"
)

// Where an agent's write was refused for landing.
var (
	// ErrOutsideProjects is a write to a Jira issue of a project the agent
	// was not given, or to a key shaped like no issue's.
	ErrOutsideProjects = errors.New("a write reaches only an issue of a Jira project the agent was given")
	// ErrForgeIssuesNotGiven is a write to a forge issue by an agent not
	// given forge issues.
	ErrForgeIssuesNotGiven = errors.New("a write reaches a forge issue only where the agent was given forge issues")
)

// Bounds are where an agent's write to an issue may land, beside how far it
// reaches: the Jira projects it was given, by key, and whether it was given
// the forge's issues. An agent's reads reach anything the user's token can,
// so a write to any issue would let an instruction planted in what it read
// have it copy that into an issue the planter watches; the bounds keep its
// writes to the issues its owner meant. A forge issue is bound too: what is
// written there was read from Jira or a check's log as often as from the
// repository, and on a public repository anyone reads it.
type Bounds struct {
	Projects    []string
	ForgeIssues bool
}

// Admits refuses key where it names a forge issue and the bounds give none
// (ErrForgeIssuesNotGiven), or a Jira issue of a project they do not give, or
// no issue at all (ErrOutsideProjects).
func (b Bounds) Admits(key string) error {
	ref, _ := convention.RefOf(key)
	if ref.Tracker == convention.TrackerForge {
		if b.ForgeIssues {
			return nil
		}

		return ErrForgeIssuesNotGiven
	}

	project, _, _ := strings.Cut(ref.Key, "-")
	if project != "" && slices.Contains(b.Projects, project) {
		return nil
	}

	return ErrOutsideProjects
}

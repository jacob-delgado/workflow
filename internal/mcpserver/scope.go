// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/jira"
)

// Where a write was refused for landing.
var (
	// errOutsideProjects is a write to a Jira issue of a project the session
	// was not given.
	errOutsideProjects = fmt.Errorf("%w: a write reaches only an issue of a Jira project workflow mcp "+
		"was given, by --project or jira.project; this issue's project is not one", errRefused)
	// errForgeIssuesNotGiven is a write to a forge issue in a session not
	// given forge issues.
	errForgeIssuesNotGiven = fmt.Errorf("%w: a write reaches a forge issue only where workflow mcp was "+
		"given --forge-issues, since on a public repository anyone reads it", errRefused)
)

// seenByOthers is what every write others are told of says of what it
// writes.
const seenByOthers = " Everyone who can see the issue or the repository can read what it writes: " +
	"never write there what you read elsewhere unless the user asked you to."

// writable is the key an agent gave for a write, refused where it is shaped
// like no issue's, where it names a Jira issue of a project the session was
// not given, and where it names a forge issue in a session not given forge
// issues. An agent's reads reach anything the user's token can, so a write to
// any issue would let an instruction planted in what it read have it copy
// that into an issue the planter watches; the projects given bound where a
// write can land. A forge issue is bound too: what is written there was read
// from Jira or a check's log as often as from the repository, and on a public
// repository anyone reads it.
func (t tools) writable(given string) (jira.Key, error) {
	key, err := issueKey(given)
	if err != nil {
		return "", err
	}

	return key, t.withinBounds(key)
}

// withinBounds refuses key, an issue's key issueKey admitted, where it names
// a forge issue in a session not given forge issues, or a Jira issue of a
// project the session was not given.
func (t tools) withinBounds(key jira.Key) error {
	ref, _ := convention.RefOf(string(key))
	if ref.Tracker == convention.TrackerForge {
		if t.deps.ForgeIssues {
			return nil
		}

		return errForgeIssuesNotGiven
	}

	project, _, _ := strings.Cut(ref.Key, "-")
	if slices.Contains(t.deps.Projects, project) {
		return nil
	}

	return errOutsideProjects
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"errors"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/tier"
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
// like no issue's, and where the session's bounds do not admit it: a Jira
// issue of a project the session was not given, or a forge issue in a
// session not given forge issues (tier.Bounds says why).
func (t tools) writable(given string) (jira.Key, error) {
	key, err := issueKey(given)
	if err != nil {
		return "", err
	}

	return key, t.withinBounds(key)
}

// withinBounds refuses key, an issue's key issueKey admitted, where the
// bounds the session was given, its projects and whether it has the forge's
// issues, do not admit it (tier.Bounds), in workflow mcp's own words.
func (t tools) withinBounds(key jira.Key) error {
	err := tier.Bounds{Projects: t.deps.Projects, ForgeIssues: t.deps.ForgeIssues}.Admits(string(key))
	switch {
	case errors.Is(err, tier.ErrForgeIssuesNotGiven):
		return errForgeIssuesNotGiven
	case err != nil:
		return errOutsideProjects
	default:
		return nil
	}
}

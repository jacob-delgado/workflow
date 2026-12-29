// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/jira"
)

// keyNoTrackerHolds is a key shaped like no issue of Jira's or the forge's,
// which a tracker's path would read as a step up from the issue.
const keyNoTrackerHolds = ".."

func TestEveryToolOfOneIssueRefusesAKeyShapedLikeNone(t *testing.T) {
	t.Parallel()

	calls := everyWrite()
	calls[toolIssueRead] = writeCall{toolIssueRead, map[string]any{}}
	calls[toolStatusChanges] = writeCall{toolStatusChanges, map[string]any{}}
	calls[toolPages] = writeCall{toolPages, map[string]any{}}

	for name, each := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			made := &writes{}
			deps := writingDeps(made)
			asked := func(key jira.Key) { made.record("read " + string(key)) }
			deps.Jira.Issue = func(_ context.Context, key jira.Key) (jira.IssueDetail, error) {
				asked(key)

				return jira.IssueDetail{}, nil
			}
			deps.Jira.Transitions = func(_ context.Context, key jira.Key) ([]jira.Transition, error) {
				asked(key)

				return nil, nil
			}
			deps.Jira.LinkedPages = func(_ context.Context, key jira.Key) ([]jira.RemoteLink, error) {
				asked(key)

				return nil, nil
			}
			session := serve(t, deps)

			args := map[string]any{keyArg: keyNoTrackerHolds}
			for arg, value := range each.args {
				if arg != keyArg {
					args[arg] = value
				}
			}

			// Act
			result := call(t, session, each.tool, args)

			// Assert
			if !strings.HasPrefix(failure(result), "refused: ") || len(made.made) != 0 {
				t.Errorf("%s of %q: %q, asked %v; want it refused before any tracker is asked",
					each.tool, keyNoTrackerHolds, failure(result), made.made)
			}
		})
	}
}

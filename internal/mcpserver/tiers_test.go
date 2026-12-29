// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/mcpserver"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// grantedDeps are deps over trackerSeams granting grant.
func grantedDeps(grant tier.Tier) mcpserver.Deps {
	return mcpserver.Deps{
		Jira: trackerSeams(), Config: config.Default(), Grant: grant, Version: testName, Projects: []string{project},
	}
}

func TestEveryReadIsReadOnlyAndEveryWriteIsNot(t *testing.T) {
	t.Parallel()

	// Arrange
	reads := toolNames(t, serve(t, grantedDeps(tier.Read)))

	// Act
	offered := toolNames(t, serve(t, grantedDeps(tier.Notify)))

	// Assert
	for name, hints := range offered {
		_, isRead := reads[name]
		if hints == nil || hints.ReadOnlyHint != isRead || hints.DestructiveHint == nil ||
			(isRead && *hints.DestructiveHint) {
			t.Errorf("%s's hints = %+v, want read-only %v, and a read never destructive", name, hints, isRead)
		}
	}
}

func TestSummaryNamesSummaryPostWhereItIsOffered(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, grantedDeps(tier.Local))

	// Act
	about := offeredTool(t, session, "summary").Description

	// Assert
	if !strings.Contains(about, "summary_post") || strings.Contains(about, "never offered") {
		t.Errorf("summary's description at local = %q, want it to name summary_post", about)
	}
}

func TestSummarySaysPostingIsNotOfferedWhereItIsNot(t *testing.T) {
	t.Parallel()

	// Arrange
	session := serve(t, grantedDeps(tier.Read))

	// Act
	about := offeredTool(t, session, "summary").Description

	// Assert
	if strings.Contains(about, "summary_post") || !strings.Contains(about, "not offered at this tier") {
		t.Errorf("summary's description at read = %q, want posting said not offered at this tier", about)
	}
}

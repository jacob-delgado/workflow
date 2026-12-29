// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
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

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/tier"
)

func TestACommandIsReadForTheWritesItNames(t *testing.T) {
	t.Parallel()

	// Arrange
	cmd := &cobra.Command{Use: "pr", Annotations: cmdkit.Makes(tier.Push, tier.OpenPullRequest, tier.Announce)}

	// Act
	writes, named := cmdkit.WritesOf(cmd)

	// Assert
	if want := []tier.Write{tier.Push, tier.OpenPullRequest, tier.Announce}; !named || !slices.Equal(writes, want) {
		t.Errorf("WritesOf = %v, named %v; want %v, named", writes, named, want)
	}
}

func TestACommandThatNamesNoWriteIsReadAsNamingNone(t *testing.T) {
	t.Parallel()

	// Act
	writes, named := cmdkit.WritesOf(&cobra.Command{Use: "unnamed"})

	// Assert
	if named || writes != nil {
		t.Errorf("WritesOf = %v, named %v; want none, unnamed", writes, named)
	}
}

func TestACommandReachesAsFarAsItsFurthestWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	cmd := &cobra.Command{Use: "pr", Annotations: cmdkit.Makes(tier.OpenPullRequest, tier.Announce, tier.Push)}

	// Act
	reach := cmdkit.ReachOf(cmd)

	// Assert
	if reach != tier.Broadcast {
		t.Errorf("ReachOf = %v, want broadcast", reach)
	}
}

func TestACommandThatNamesNoWriteReachesAsFarAsAnyCould(t *testing.T) {
	t.Parallel()

	// Act
	reach := cmdkit.ReachOf(&cobra.Command{Use: "unnamed"})

	// Assert
	if reach != tier.Credential {
		t.Errorf("ReachOf = %v, want credential: a command named nowhere is taken at its worst", reach)
	}
}

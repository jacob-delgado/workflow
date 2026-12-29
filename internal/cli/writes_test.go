// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/tier"
)

func TestEveryWriteCommandNamesAKnownWrite(t *testing.T) {
	t.Parallel()

	for _, cmd := range runnableCommands(cli.NewRootCmd(cmdkit.Prompt{})) {
		t.Run(cmd.CommandPath(), func(t *testing.T) {
			t.Parallel()

			// Act
			writes, named := cmdkit.WritesOf(cmd)

			// Assert
			if !named {
				t.Fatalf("%s names no write: name each it makes, or tier.NoWrite", cmd.CommandPath())
			}

			for _, write := range writes {
				if !knownWrite(write) || write == tier.NoWrite && len(writes) > 1 {
					t.Errorf("%s names %q among %v: name only writes internal/tier names, or NoWrite alone",
						cmd.CommandPath(), write, writes)
				}
			}
		})
	}
}

// runnableCommands is root and every command under it that runs, rather
// than only holding others.
func runnableCommands(root *cobra.Command) []*cobra.Command {
	var runnable []*cobra.Command

	if root.Runnable() {
		runnable = append(runnable, root)
	}

	for _, child := range root.Commands() {
		runnable = append(runnable, runnableCommands(child)...)
	}

	return runnable
}

// knownWrite reports whether internal/tier names write, NoWrite among them.
func knownWrite(write tier.Write) bool {
	return write == tier.NoWrite || slices.Contains(tier.Writes(), write)
}

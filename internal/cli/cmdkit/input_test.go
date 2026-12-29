// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit_test

import (
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
)

// readInput is a command that reads its standard input to the end into read.
func readInput(read *string) func(cmd *cobra.Command, _ []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		got, err := io.ReadAll(cmdkit.InputOf(cmd))
		*read = string(got)

		return err //nolint:wrapcheck // a strings.Reader's, which never fails
	}
}

func TestACommandReadsTheInputItsEnvironmentNames(t *testing.T) {
	t.Parallel()

	// Arrange
	var read string

	env := clitest.EnvironmentFor(t, clitest.Place{
		Dir: t.TempDir(), Home: clitest.Home(t), Input: strings.NewReader("hello\n"),
	})

	// Act
	_, err := runTree(t, probeTree(env, readInput(&read)), probeCommand)

	// Assert
	if err != nil || read != "hello\n" {
		t.Errorf("read %q (%v), want the environment's input", read, err)
	}
}

func TestACommandWhoseEnvironmentNamesNoInputReadsItsEnd(t *testing.T) {
	t.Parallel()

	// Arrange
	var read string

	env, _ := inATempDir(t)

	// Act
	_, err := runTree(t, probeTree(env, readInput(&read)), probeCommand)

	// Assert
	if err != nil || read != "" {
		t.Errorf("read %q (%v), want an input already at its end", read, err)
	}
}

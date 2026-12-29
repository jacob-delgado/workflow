// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup_test

// A save of the home file holds the save lock Where carries, so a save
// another workflow holds it for is waited on, and refused once it holds it
// longer than a save waits.

import (
	"errors"
	"os"
	"testing"
	"testing/synctest"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// heldByAnother is a Where whose home directory holds a file, and whose
// save lock, kept in a state directory of the test's own, is held for it as
// another workflow saving it would hold it, until the test ends.
func heldByAnother(t *testing.T) setup.Where {
	t.Helper()

	where := setup.Where{HomeDir: t.TempDir(), Locks: config.SaveLocksIn(t.TempDir())}

	unlock, err := where.Locks.Hold(config.Files{Home: where.Path()})
	if err != nil {
		t.Fatalf("holding the save lock: %v", err)
	}

	t.Cleanup(unlock)

	return where
}

func TestSavingTheHomeFileIsRefusedWhileAnotherWorkflowHoldsTheSaveLock(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		where := heldByAnother(t)

		// Act
		undo, err := where.Save(config.Default())

		// Assert
		_, statErr := os.Lstat(where.Path())
		if !errors.Is(err, config.ErrSaveLocked) || !errors.Is(statErr, os.ErrNotExist) || undo != nil {
			t.Errorf("Save = %v, the file: %v, an Undo: %t; want %v, no file written and nothing to undo",
				err, statErr, undo != nil, config.ErrSaveLocked)
		}
	})
}

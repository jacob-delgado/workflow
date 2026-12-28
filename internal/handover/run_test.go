// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package handover_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/jacob-delgado/workflow/internal/handover"
)

// in names dir as the directory a run hands files over in.
func in(dir string) func() (string, error) {
	return func() (string, error) { return dir, nil }
}

// gone reports whether nothing is at path.
func gone(path string) bool {
	_, err := os.Stat(path)

	return errors.Is(err, fs.ErrNotExist)
}

func TestARunTakesAwayEveryFileItHandedOverAsItEnds(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	run := handover.NewRun(in(dir))
	second := handed()
	second.ID = "SECONDSESS"

	first, err := run.Write(handed())
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	other, err := run.Write(second)
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	// Act
	err = run.RemoveAll()

	// Assert
	if err != nil || !gone(first) || !gone(other) {
		t.Errorf("remove all: %v; first gone %v, second gone %v; want both gone", err, gone(first), gone(other))
	}
}

func TestARunLeavesAnotherRunsFiles(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	mine, theirs := handover.NewRun(in(dir)), handover.NewRun(in(dir))
	second := handed()
	second.ID = "THEIRSESSN"

	_, err := mine.Write(handed())
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	kept, err := theirs.Write(second)
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	// Act
	err = mine.RemoveAll()

	// Assert
	if err != nil || gone(kept) {
		t.Errorf("remove all: %v; the other run's file gone: %v, want it kept", err, gone(kept))
	}
}

func TestARunRemovesARevokedFileOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	run := handover.NewRun(in(dir))

	path, err := run.Write(handed())
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	// Act
	err = run.Remove(handed().ID)

	// Assert
	if err != nil || !gone(path) {
		t.Fatalf("remove: %v, gone %v; want the file gone", err, gone(path))
	}

	err = run.RemoveAll()
	if err != nil {
		t.Errorf("remove all after: %v, want nothing left to fail on", err)
	}
}

func TestARunWithNowhereToHandOverSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	run := handover.NewRun(func() (string, error) { return "", handover.ErrNoDir })

	// Act
	_, err := run.Write(handed())

	// Assert
	if !errors.Is(err, handover.ErrNoDir) {
		t.Errorf("err = %v, want ErrNoDir", err)
	}
}

func TestARunWhoseDirectoryIsGoneSaysSoAsItEnds(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := filepath.Join(t.TempDir(), "workflow")
	reachable := true
	run := handover.NewRun(func() (string, error) {
		if !reachable {
			return "", handover.ErrNoDir
		}

		return dir, nil
	})

	_, err := run.Write(handed())
	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	reachable = false

	// Act
	err = run.RemoveAll()

	// Assert
	if !errors.Is(err, handover.ErrNoDir) {
		t.Errorf("err = %v, want ErrNoDir", err)
	}
}

func TestARunWhoseFileCannotBeWrittenKeepsNoRecordOfIt(t *testing.T) {
	t.Parallel()

	// Arrange
	blocked := filepath.Join(t.TempDir(), "a-file")

	err := os.WriteFile(blocked, nil, 0o600)
	if err != nil {
		t.Fatalf("arranging: %v", err)
	}

	run := handover.NewRun(in(filepath.Join(blocked, "workflow")))

	// Act
	_, err = run.Write(handed())

	// Assert
	if err == nil || run.RemoveAll() != nil {
		t.Errorf("write: %v; want it refused, and nothing for the run's end to take away", err)
	}
}

func TestARunRemovesOnlyTheRevokedFile(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	run := handover.NewRun(in(dir))
	second := handed()
	second.ID = "SECONDSESS"

	kept, err := run.Write(second)
	if err == nil {
		_, err = run.Write(handed())
	}

	if err != nil {
		t.Fatalf("writing: %v", err)
	}

	// Act
	err = run.Remove(handed().ID)

	// Assert
	if err != nil || gone(kept) {
		t.Errorf("remove: %v; the other session's file gone: %v, want it kept", err, gone(kept))
	}
}

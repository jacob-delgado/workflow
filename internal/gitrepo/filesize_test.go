// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package gitrepo_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/gitrepo"
)

// fileLimit is the most a FileAt in these tests reads, in bytes.
const fileLimit = 10

// The reads of a.md on origin/main: its size, then its bytes.
const (
	sizeOfA = "git -C /work cat-file -s origin/main:a.md"
	blobOfA = "git -C /work cat-file blob origin/main:a.md"
)

func TestFileAtRefusesAFileLargerThanItsLimitUnread(t *testing.T) {
	t.Parallel()

	// Arrange
	// No answer for the blob: reading it fails the test.
	repo := gitrepo.At(fakeRunner(t, map[string]reply{
		verifyOriginRef: {out: []byte("0123abcd\n")},
		sizeOfA:         {out: []byte("11\n")},
	}), workDir)

	// Act
	content, found, err := repo.FileAt(t.Context(), "origin/main", []string{markdownFile}, fileLimit)

	// Assert
	if !errors.Is(err, gitrepo.ErrFileTooLarge) || found || content != nil {
		t.Errorf("FileAt = %q, %v, %v, want ErrFileTooLarge and nothing read", content, found, err)
	}
}

func TestFileAtReadsAFileOfExactlyItsLimit(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := gitrepo.At(fakeRunner(t, map[string]reply{
		verifyOriginRef: {out: []byte("0123abcd\n")},
		sizeOfA:         {out: []byte("10\n")},
		blobOfA:         {out: []byte("0123456789")},
	}), workDir)

	// Act
	content, found, err := repo.FileAt(t.Context(), "origin/main", []string{markdownFile}, fileLimit)

	// Assert
	if err != nil || !found || string(content) != "0123456789" {
		t.Errorf("FileAt = %q, %v, %v, want the ten bytes", content, found, err)
	}
}

func TestFileAtRefusesASizeThatIsNotANumber(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := gitrepo.At(fakeRunner(t, map[string]reply{
		verifyOriginRef: {out: []byte("0123abcd\n")},
		sizeOfA:         {out: []byte("ten\n")},
	}), workDir)

	// Act
	_, found, err := repo.FileAt(t.Context(), "origin/main", []string{markdownFile}, fileLimit)

	// Assert
	if !errors.Is(err, gitrepo.ErrNotACount) || found {
		t.Errorf("FileAt = %v, %v, want ErrNotACount", found, err)
	}
}

func TestFileAtPassesOverAPathThatIsNoFile(t *testing.T) {
	t.Parallel()

	// Arrange
	// git sizes a directory, and cannot read it as a file.
	repo := gitrepo.At(fakeRunner(t, map[string]reply{
		verifyOriginRef: {out: []byte("0123abcd\n")},
		sizeOfA:         {out: []byte("4\n")},
		blobOfA:         {err: errNotIgnored},
		"git -C /work cat-file -s origin/main:b.md":   {out: []byte("2\n")},
		"git -C /work cat-file blob origin/main:b.md": {out: []byte("b\n")},
	}), workDir)

	// Act
	content, found, err := repo.FileAt(t.Context(), "origin/main", []string{markdownFile, "b.md"}, fileLimit)

	// Assert
	if err != nil || !found || string(content) != "b\n" {
		t.Errorf("FileAt = %q, %v, %v, want b.md's content", content, found, err)
	}
}

func TestAFileAtWhoseBlobReadTimedOutSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	hung, _ := hungRunner()
	sized := fakeRunner(t, map[string]reply{
		verifyOriginRef: {out: []byte("0123abcd\n")},
		sizeOfA:         {out: []byte("2\n")},
	})
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if len(args) > 3 && args[3] == "blob" {
			return hung(ctx, name, args...)
		}

		return sized(ctx, name, args...)
	}

	// Act
	_, _, err := gitrepo.At(run, workDir).FileAt(t.Context(), "origin/main", []string{markdownFile}, fileLimit)

	// Assert
	if !timedOutNotMissing(err) {
		t.Errorf("FileAt = %v, want the timeout", err)
	}
}

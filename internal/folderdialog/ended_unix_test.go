// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package folderdialog_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// TestADialogOpenWhenItsContextEndsIsClosed runs a stand-in for zenity that
// never answers, as a dialog left open does, through proc.Capture, which
// System hands every dialog: the context ending, as a page that leaves ends
// its request's, kills it rather than leave it open on the desktop.
func TestADialogOpenWhenItsContextEndsIsClosed(t *testing.T) {
	t.Parallel()

	// Arrange
	standIn := filepath.Join(t.TempDir(), zenity)

	err := os.WriteFile(standIn, []byte("#!/bin/sh\nexec sleep 60\n"), 0o700)
	if err != nil {
		t.Fatalf("writing the stand-in: %v", err)
	}

	desktop := linux(onX11(), map[string]string{zenity: standIn}, proc.Capture)

	dialog, found := desktop.Find()
	if !found {
		t.Fatal("found no dialog, want one")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	started := time.Now()

	// Act
	_, err = dialog.Choose(ctx)

	// Assert
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the context's end", err)
	}

	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("the dialog stayed open %s after its context ended, want it killed", waited)
	}
}

// TestSystemIsThisMachine checks System reads the machine it runs on.
func TestSystemIsThisMachine(t *testing.T) {
	t.Parallel()

	// Act
	desktop := folderdialog.System()

	// Assert
	if desktop.GOOS != runtime.GOOS || desktop.Getenv == nil || desktop.LookPath == nil || desktop.Run == nil {
		t.Errorf("System() = %+v, want every part of this machine set", desktop)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"os"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/gittest"
)

// TestMain clears the variables that tell git which repository to use before
// any test runs, as every command's tests do: a hook exports them
// (githooks(5)), and a git started under them would work on the repository
// they name. No command here starts git, so there is no fixture that writes
// with it to prove that by; clearing them keeps one from ever relying on it.
// The tests then run in the process clitest.Main readies for them.
func TestMain(m *testing.M) {
	// Running the tests anyway would be running them against that repository.
	err := gittest.ClearLocalVariables()
	if err != nil {
		panic(err)
	}

	os.Exit(clitest.Main(m))
}

// wantExit fails the test unless err exits with want. It lives beside the
// tests that assert with it, since cmd/testshape follows an Assert's failure
// helper only within its own test package.
func wantExit(t *testing.T, err error, want int) {
	t.Helper()

	if got := cli.ExitStatus(err); got != want {
		t.Errorf("ExitStatus(%v) = %d, want %d", err, got, want)
	}
}

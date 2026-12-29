// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

func TestDoctorRefusesAConfigurationHoldingATerminalControlWithoutPrintingIt(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), `{"messaging": {"client_id": "x", `+
		`"channel": "\u001b]52;c;ZWNobyBoaQ==\u0007\u001b[2K#team"}}`)

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "doctor")

	// Assert
	wantExit(t, err, 3)

	if !strings.Contains(printed.Stdout+printed.Stderr, "messaging.channel") ||
		strings.ContainsAny(printed.Stdout+printed.Stderr, "\x1b\x07") {
		t.Errorf("doctor printed a terminal control from the configuration, or named no setting:\nstdout:\n%q\nstderr:\n%q",
			printed.Stdout, printed.Stderr)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Bare workflow with no terminal to open the interface on says what to run
// instead, as a call to correct, rather than failing on the terminal.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli"
	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/tui"
	"github.com/jacob-delgado/workflow/internal/webserver"
)

// errNoSuchDevice is the failure to open /dev/tty with no controlling terminal.
var errNoSuchDevice = errors.New("open /dev/tty: no such device or address")

func TestBareWorkflowWithNoTerminalSaysWhatToRunAndExits2(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	// tui.Run's own failure where there is no terminal: the sentinel, then
	// why the terminal could not be opened.
	noTerminal := func(context.Context, tui.Model, io.Reader, io.Writer) (tui.Next, error) {
		return tui.Next{}, fmt.Errorf("%w: %w", tui.ErrNoTerminal, errNoSuchDevice)
	}

	noWeb := func(cli.WebAt) cli.RunWeb {
		return func(context.Context, config.Config, webserver.Deps, webserver.Info, io.Writer) error {
			t.Error("bare workflow served the web")

			return nil
		}
	}

	// Act
	_, _, err := executeRoot(t, clitest.Place{Dir: dir, Home: clitest.Home(t)}, noTerminal, noWeb)

	// Assert
	if cli.ExitStatus(err) != 2 {
		t.Errorf("bare workflow with no terminal exits %d (%v), want 2, a call to correct", cli.ExitStatus(err), err)
	}

	for _, want := range []string{"no terminal", "workflow help agents"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("bare workflow with no terminal = %v, want it to say %q", err, want)
		}
	}
}

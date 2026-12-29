// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// The Repositories pane switches directory by ending the interface and
// asking for the next one to open elsewhere; the root command opens it there,
// wired to that directory, or, when it cannot, reopens where it was and says
// why.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/tui"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// twoDirectories are a directory to start in and one to switch to, each named
// so the interface's top row tells them apart.
func twoDirectories(t *testing.T) (string, string) {
	t.Helper()

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	start, other := filepath.Join(root, "start"), filepath.Join(root, "elsewhere")
	for _, dir := range []string{start, other} {
		err = os.Mkdir(dir, 0o750)
		if err != nil {
			t.Fatal(err)
		}
	}

	return start, other
}

// shown is an interface's screen as the user would read it.
func shown(model tui.Model) string {
	return ansi.Strip(model.View().Content)
}

func TestASwitchOpensTheInterfaceAgainWhereItWasAskedToGo(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)

	// Act
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, []tui.Next{tui.SwitchTo(other)})

	// Assert
	if ran.err != nil || ran.interfaces != 2 {
		t.Fatalf("workflow = %v, opened %d interfaces; want two", ran.err, ran.interfaces)
	}

	if spine := ran.spine(); !strings.Contains(spine, "elsewhere") {
		t.Errorf("the second interface's top row = %q, want it working in elsewhere", spine)
	}

	if !strings.Contains(shown(ran.model), "switched to") {
		t.Errorf("the second interface does not say it switched:\n%s", shown(ran.model))
	}
}

func TestASwitchMovesTheWorkingDirectory(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)

	// Act
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, []tui.Next{tui.SwitchTo(other)})

	// Assert
	// Whatever the new session runs — an editor, a hook — starts there too.
	if here := ran.workingDir(); here != other {
		t.Errorf("working directory = %q, want %s", here, other)
	}
}

func TestASwitchThatCannotBeMadeStaysWhereItWasAndSaysWhy(t *testing.T) {
	t.Parallel()

	cases := map[string]func(t *testing.T, other string) string{
		"a directory not there": func(_ *testing.T, other string) string {
			return filepath.Join(other, "gone")
		},
	}

	for name, target := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			start, other := twoDirectories(t)
			destination := target(t, other)

			// Act
			ran := runRootSwitching(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, []tui.Next{tui.SwitchTo(destination)})

			// Assert
			if ran.err != nil || ran.interfaces != 2 {
				t.Fatalf("workflow = %v, opened %d interfaces; want the first reopened", ran.err, ran.interfaces)
			}

			if spine := ran.spine(); !strings.Contains(spine, "start") {
				t.Errorf("the reopened interface's top row = %q, want it still in start", spine)
			}

			if !strings.Contains(shown(ran.model), "could not switch to") {
				t.Errorf("the reopened interface does not say why:\n%s", shown(ran.model))
			}

			if here := ran.workingDir(); here != start {
				t.Errorf("working directory = %q, want it left in %s", here, start)
			}
		})
	}
}

// errMoveRefused is the operating system refusing to move the process.
var errMoveRefused = errors.New("chdir: permission denied")

// runRootUnmoving is runRootSwitching in a process the operating system will
// not move to another directory.
func runRootUnmoving(t *testing.T, where clitest.Place, nexts []tui.Next, args ...string) *rootRun {
	t.Helper()

	ran := rootRun{nexts: nexts, env: clitest.EnvironmentFor(t, where)}
	ran.env.Chdir = func(string) error { return errMoveRefused }

	ran.stdout, ran.stderr, ran.err = executeRootIn(t, ran.env, ran.runInterface, ran.serveWebAt, args...)

	return &ran
}

func TestASwitchTheProcessCannotMoveForStaysWhereItWasAndSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)

	// Act
	// The directory is there and its configuration loads, but the process
	// cannot be moved into it.
	ran := runRootUnmoving(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, []tui.Next{tui.SwitchTo(other)})

	// Assert
	if ran.err != nil || ran.interfaces != 2 {
		t.Fatalf("workflow = %v, opened %d interfaces; want the first reopened", ran.err, ran.interfaces)
	}

	if spine := ran.spine(); !strings.Contains(spine, "start") {
		t.Errorf("the reopened interface's top row = %q, want it still in start", spine)
	}

	if !strings.Contains(shown(ran.model), "could not switch to") {
		t.Errorf("the reopened interface does not say why:\n%s", shown(ran.model))
	}

	if here := ran.workingDir(); here != start {
		t.Errorf("working directory = %q, want it left in %s", here, start)
	}
}

func TestTheWebServerReachesAnotherDirectoryWiredAsTheFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, nil, "--web")

	// Act
	world, err := ran.deps.Reach(t.Context(), other)

	// Assert
	if err != nil || world.Info.Repository != "elsewhere" || world.Deps.Repositories.Here.Dir != other ||
		world.Deps.Reach == nil {
		t.Fatalf("Reach = %+v, %v; want elsewhere, able to switch again", world.Info, err)
	}

	if here := ran.workingDir(); here != other {
		t.Errorf("working directory = %q, want %s", here, other)
	}
}

func TestASwitchAfterTheHomeFileStoppedLoadingStaysWhereItWasAndSaysWhy(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)
	home := clitest.Home(t)
	breakHome := func() { clitest.WriteFile(t, home, `{"jira": `) }

	// Act
	ran := runRootSwitchingAfter(t, clitest.Place{Dir: start, Home: home}, []tui.Next{tui.SwitchTo(other)}, breakHome)

	// Assert
	if ran.err != nil || ran.interfaces != 2 || !strings.Contains(shown(ran.model), "could not switch to") {
		t.Fatalf("workflow = %v, opened %d interfaces, the last showing\n%s\nwant the first reopened, saying why",
			ran.err, ran.interfaces, shown(ran.model))
	}

	if here := ran.workingDir(); here != start {
		t.Errorf("working directory = %q, want it left in %s", here, start)
	}
}

func TestTheWebServerCannotReachADirectoryOnceTheHomeFileStopsLoading(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)
	home := clitest.Home(t)
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: home}, nil, "--web")
	clitest.WriteFile(t, home, `{"jira": `)

	// Act
	_, err := ran.deps.Reach(t.Context(), other)

	// Assert
	if here := ran.workingDir(); !errors.Is(err, webserver.ErrConfigurationUnreadable) || here != start {
		t.Errorf("Reach = %v, now in %q; want ErrConfigurationUnreadable, still in %s", err, here, start)
	}
}

func TestTheWebServerCannotReachADirectoryWhereTheHomeFilesKeysWouldBeRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	// The home file is read again for the directory reached, so a hand edit
	// made since the server started is what decides it.
	start, other := twoDirectories(t)
	home := clitest.Home(t)
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: home}, nil, "--web")
	clitest.WriteFile(t, home, `{"ui": {"keys": {"no-such-action": "x"}}}`)

	// Act
	_, err := ran.deps.Reach(t.Context(), other)

	// Assert
	if !errors.Is(err, webserver.ErrConfigurationRefused) {
		t.Errorf("Reach = %v, want webserver.ErrConfigurationRefused", err)
	}
}

func TestTheWebServerCannotReachADirectoryWhenTheHomeFileCannotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	if os.Geteuid() == 0 {
		t.Skip("root opens a file whatever its mode, so the sealed one would be read")
	}

	// A home file that cannot be read would fail the switch after the process
	// had moved; it is refused before.
	start, other := twoDirectories(t)
	home := clitest.Home(t)
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: home}, nil, "--web")

	err := os.WriteFile(filepath.Join(home, ".workflow.json"), []byte("{}\n"), 0o000)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	_, err = ran.deps.Reach(t.Context(), other)

	// Assert
	if here := ran.workingDir(); !errors.Is(err, webserver.ErrConfigurationUnreadable) || here != start {
		t.Errorf("Reach = %v, now in %q; want ErrConfigurationUnreadable, still in %s", err, here, start)
	}
}

func TestTheWebServerCannotReachADirectoryNotThere(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, nil, "--web")

	// Act
	_, err := ran.deps.Reach(t.Context(), filepath.Join(other, "gone"))

	// Assert
	if here := ran.workingDir(); !errors.Is(err, workdirs.ErrNotFound) || here != start {
		t.Errorf("Reach = %v, now in %q; want workdirs.ErrNotFound, still in %s", err, here, start)
	}
}

func TestTheWebServerCannotReachADirectoryTheProcessCannotMoveTo(t *testing.T) {
	t.Parallel()

	// Arrange
	start, other := twoDirectories(t)
	ran := runRootUnmoving(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, nil, "--web")

	// Act
	_, err := ran.deps.Reach(t.Context(), other)

	// Assert
	if here := ran.workingDir(); !errors.Is(err, errMoveRefused) || here != start {
		t.Errorf("Reach = %v, now in %q; want the move's failure, still in %s", err, here, start)
	}
}

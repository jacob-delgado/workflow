// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package folderdialog_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/proc"
)

// The programs the desktops' dialogs are, as these tests find them.
const (
	zenity      = "zenity"
	kdialog     = "kdialog"
	osascript   = "osascript"
	zenityPath  = "/usr/bin/zenity"
	kdialogPath = "/usr/bin/kdialog"
)

// asked is what a fake runner was handed: the program and the context it was
// run under.
type asked struct {
	program proc.Command
	ctx     context.Context //nolint:containedctx // the context a run was handed, kept for the test to check
	runs    int
}

// answering is a runner that keeps what it was asked and answers output and
// err, as proc.Capture would.
func answering(output string, err error) (folderdialog.Runner, *asked) {
	kept := &asked{}

	return func(ctx context.Context, program proc.Command, _ []byte) ([]byte, error) {
		kept.program, kept.ctx = program, ctx
		kept.runs++

		return []byte(output), err
	}, kept
}

// linux is a Linux desktop whose environment holds variables, whose PATH
// holds the programs at the paths given by name, and whose programs run.
func linux(variables map[string]string, programs map[string]string, run folderdialog.Runner) folderdialog.Desktop {
	return folderdialog.Desktop{
		GOOS:   "linux",
		Getenv: func(name string) string { return variables[name] },
		LookPath: func(name string) (string, error) {
			path, found := programs[name]
			if !found {
				return "", proc.ErrNotFound
			}

			return path, nil
		},
		Run: run,
	}
}

// mac is a macOS desktop whose programs run.
func mac(run folderdialog.Runner) folderdialog.Desktop {
	return folderdialog.Desktop{GOOS: "darwin", Run: run}
}

// onLinux is a Linux desktop drawn on X11, with zenity and kdialog on its
// PATH, whose programs run.
func onLinux(run folderdialog.Runner) folderdialog.Desktop {
	return linux(onX11(), both(), run)
}

// both is a PATH that holds zenity and kdialog.
func both() map[string]string {
	return map[string]string{zenity: zenityPath, kdialog: kdialogPath}
}

// onX11 is the environment of a desktop drawn on X11.
func onX11() map[string]string {
	return map[string]string{"DISPLAY": ":0"}
}

// opened is the program the dialog desktop finds runs once it is opened,
// failing the test where it finds none.
func opened(t *testing.T, desktop folderdialog.Desktop, kept *asked) proc.Command {
	t.Helper()

	dialog, found := desktop.Find()
	if !found {
		t.Fatal("found no dialog, want one")
	}

	_, _ = dialog.Choose(t.Context())

	return kept.program
}

func TestTheZeroDesktopFindsNoDialog(t *testing.T) {
	t.Parallel()

	// Act
	_, found := folderdialog.Desktop{}.Find()

	// Assert
	if found {
		t.Error("the zero Desktop found a dialog, want none, so a test's world opens none")
	}
}

func TestASystemWithNoDialogOfItsOwnFindsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	run, _ := answering("", nil)
	desktop := linux(onX11(), both(), run)
	desktop.GOOS = "windows"

	// Act
	_, found := desktop.Find()

	// Assert
	if found {
		t.Error("found a dialog on windows, want none: the page keeps its own list there")
	}
}

func TestMacOSChoosesInOsascriptBroughtToTheFront(t *testing.T) {
	t.Parallel()

	// Arrange
	run, kept := answering("/Users/ana/src/api/\n", nil)

	// Act
	program := opened(t, mac(run), kept)

	// Assert
	want := proc.Command{
		Name: osascript, Path: "/usr/bin/osascript",
		Args: []string{
			"-e", "activate",
			"-e", `POSIX path of (choose folder with prompt "Choose a folder to switch to")`,
		},
	}
	if program.Name != want.Name || program.Path != want.Path || !slices.Equal(program.Args, want.Args) {
		t.Errorf("ran %+v, want %+v", program, want)
	}
}

func TestLinuxChoosesInZenityFirst(t *testing.T) {
	t.Parallel()

	// Arrange
	run, kept := answering("/home/ana/src/api\n", nil)

	// Act
	program := opened(t, onLinux(run), kept)

	// Assert
	want := []string{"--file-selection", "--directory", "--title=Choose a folder to switch to"}
	if program.Path != zenityPath || !slices.Equal(program.Args, want) {
		t.Errorf("ran %s %q, want %s %q", program.Path, program.Args, zenityPath, want)
	}
}

func TestLinuxChoosesInKdialogWhereThereIsNoZenity(t *testing.T) {
	t.Parallel()

	// Arrange
	run, kept := answering("/home/ana/src/api\n", nil)
	desktop := linux(map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
		map[string]string{kdialog: kdialogPath}, run)

	// Act
	program := opened(t, desktop, kept)

	// Assert
	want := []string{"--getexistingdirectory", "--title", "Choose a folder to switch to"}
	if program.Path != kdialogPath || !slices.Equal(program.Args, want) {
		t.Errorf("ran %s %q, want %s %q", program.Path, program.Args, kdialogPath, want)
	}
}

func TestLinuxFindsNoDialog(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		variables, programs map[string]string
	}{
		"without a display, though both are there": {variables: map[string]string{}, programs: both()},
		"with a display, but neither program":      {variables: onX11(), programs: map[string]string{}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run, _ := answering("", nil)

			// Act
			_, found := linux(tt.variables, tt.programs, run).Find()

			// Assert
			if found {
				t.Error("found a dialog, want none")
			}
		})
	}
}

func TestChooseAnswersTheFolderChosen(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		desktop func(run folderdialog.Runner) folderdialog.Desktop
		output  string
		want    string
	}{
		"osascript's, ending in a slash": {
			desktop: mac,
			output:  "/Users/ana/src/api/\n", want: "/Users/ana/src/api",
		},
		"zenity's": {
			desktop: onLinux,
			output:  "/home/ana/src/api\n", want: "/home/ana/src/api",
		},
		"the root": {
			desktop: onLinux,
			output:  "/\n", want: "/",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run, _ := answering(tt.output, nil)

			dialog, found := tt.desktop(run).Find()
			if !found {
				t.Fatal("found no dialog, want one")
			}

			// Act
			chosen, err := dialog.Choose(t.Context())

			// Assert
			if err != nil || chosen != tt.want {
				t.Errorf("chose %q, %v; want %q", chosen, err, tt.want)
			}
		})
	}
}

func TestClosingTheDialogChoosesNothing(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		desktop func(run folderdialog.Runner) folderdialog.Desktop
		exit    *proc.ExitError
	}{
		"osascript's User canceled": {
			desktop: mac,
			exit: &proc.ExitError{
				Program: osascript, Code: 1, Stderr: "0:91: execution error: User canceled. (-128)",
			},
		},
		"zenity's Cancel": {
			desktop: onLinux,
			exit:    &proc.ExitError{Program: zenity, Code: 1, Stderr: ""},
		},
		"zenity's Cancel, with GTK's warnings": {
			desktop: onLinux,
			exit: &proc.ExitError{
				Program: zenity, Code: 1, Stderr: "Gtk-Message: 08:01:02.345: GtkDialog mapped without a transient parent.",
			},
		},
		"kdialog's Cancel": {
			desktop: func(run folderdialog.Runner) folderdialog.Desktop {
				return linux(onX11(), map[string]string{kdialog: kdialogPath}, run)
			},
			exit: &proc.ExitError{Program: kdialog, Code: 1, Stderr: ""},
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run, _ := answering("", tt.exit)

			dialog, found := tt.desktop(run).Find()
			if !found {
				t.Fatal("found no dialog, want one")
			}

			// Act
			_, err := dialog.Choose(t.Context())

			// Assert
			if !errors.Is(err, folderdialog.ErrNothingChosen) {
				t.Errorf("err = %v, want ErrNothingChosen", err)
			}
		})
	}
}

func TestADialogThatFailsIsAFailure(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		desktop func(run folderdialog.Runner) folderdialog.Desktop
		output  string
		err     error
	}{
		"osascript failing otherwise than by a cancel": {
			desktop: mac,
			err:     &proc.ExitError{Program: osascript, Code: 1, Stderr: "execution error: Not authorized. (-1743)"},
		},
		"zenity failing with a status of its own": {
			desktop: onLinux,
			err:     &proc.ExitError{Program: zenity, Code: 255, Stderr: "zenity: unknown option"},
		},
		"a program that would not start": {
			desktop: onLinux,
			err:     proc.ErrNotFound,
		},
		"an answer that is no absolute path": {
			desktop: onLinux,
			output:  "src/api\n",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run, _ := answering(tt.output, tt.err)

			dialog, found := tt.desktop(run).Find()
			if !found {
				t.Fatal("found no dialog, want one")
			}

			// Act
			chosen, err := dialog.Choose(t.Context())

			// Assert
			if err == nil || errors.Is(err, folderdialog.ErrNothingChosen) || chosen != "" {
				t.Errorf("chose %q, %v; want a failure that is not ErrNothingChosen", chosen, err)
			}
		})
	}
}

func TestADesktopThatCannotShowItsDialogSaysSo(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		desktop func(run folderdialog.Runner) folderdialog.Desktop
		exit    *proc.ExitError
	}{
		"osascript with no one at the Mac's screen": {
			desktop: mac,
			exit: &proc.ExitError{
				Program: osascript, Code: 1, Stderr: "0:91: execution error: No user interaction allowed. (-1713)",
			},
		},
		"zenity on GTK 3, its display out of reach": {
			desktop: onLinux,
			exit: &proc.ExitError{
				Program: zenity, Code: 1, Stderr: "(zenity:4242): Gtk-WARNING **: 08:01:02.345: cannot open display: :0",
			},
		},
		"zenity on GTK 4, its display out of reach": {
			desktop: onLinux,
			exit:    &proc.ExitError{Program: zenity, Code: 1, Stderr: "Failed to open display"},
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			run, _ := answering("", tt.exit)

			dialog, found := tt.desktop(run).Find()
			if !found {
				t.Fatal("found no dialog, want one")
			}

			// Act
			_, err := dialog.Choose(t.Context())

			// Assert
			if !errors.Is(err, folderdialog.ErrCannotShow) {
				t.Errorf("err = %v, want ErrCannotShow: trying again cannot open it, nor is it a cancel", err)
			}
		})
	}
}

func TestTheDialogRunsUnderTheContextItIsOpenedUnder(t *testing.T) {
	t.Parallel()

	// Arrange
	run, kept := answering("/home/ana\n", nil)
	ctx, cancel := context.WithCancel(t.Context())

	dialog, found := onLinux(run).Find()
	if !found {
		t.Fatal("found no dialog, want one")
	}

	// Act
	_, _ = dialog.Choose(ctx)

	cancel()

	// Assert
	if kept.runs != 1 || kept.ctx == nil || kept.ctx.Err() == nil {
		t.Error("the dialog did not run under the context it was opened under, so a page that leaves would not close it")
	}
}

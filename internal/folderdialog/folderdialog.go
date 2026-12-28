// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

// Package folderdialog opens the desktop's own folder dialog, where the
// machine has one, and reads back the folder chosen in it: a browser cannot
// hand a local server a path, but the server, on the same machine, can ask
// the desktop for one. It links nothing: it drives the desktop's own program
// through internal/proc, which is what keeps the build pure Go.
package folderdialog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jacob-delgado/workflow/internal/proc"
)

var (
	// ErrNothingChosen is a dialog closed with no folder chosen: canceled,
	// which is no failure.
	ErrNothingChosen = errors.New("no folder was chosen")
	// ErrCannotShow is a desktop that has a folder dialog but cannot show it
	// to this run: no display it can reach, or no one at a Mac's screen.
	// Trying again does not open it.
	ErrCannotShow = errors.New("the desktop cannot show its folder dialog to this run")
	// errNoFolder is a dialog that closed saying it chose a folder, but
	// answered with no absolute path.
	errNoFolder = errors.New("the folder dialog answered with no absolute path")
)

// prompt is what every dialog asks, in its title or above its list.
const prompt = "Choose a folder to switch to"

// canceledStatus is the status each dialog's program exits with when it is
// closed with nothing chosen: osascript's error -128, zenity's and kdialog's
// Cancel.
const canceledStatus = 1

// Runner runs a program to its end under ctx and returns what it wrote to
// standard output. proc.Capture satisfies it, and is what System runs with:
// it bounds a run by nothing but its context, since a dialog waits on a
// person, and kills the program when that context ends.
type Runner func(ctx context.Context, program proc.Command, input []byte) ([]byte, error)

// Desktop is what finding a folder dialog reads of the machine: the system
// it is, its environment's variables, where a program is on its PATH, and how
// a program is run. It is handed in, so a test chooses each, and the zero
// Desktop, the one every test's world gets unless it sets one, finds no
// dialog. System is this machine's.
type Desktop struct {
	GOOS     string
	Getenv   func(name string) string
	LookPath func(name string) (string, error)
	Run      Runner
}

// System is this machine's Desktop: the system it runs, its environment, its
// PATH, and its programs run as proc.Capture runs them.
func System() Desktop {
	return Desktop{GOOS: runtime.GOOS, Getenv: os.Getenv, LookPath: proc.LookPath, Run: proc.Capture}
}

// Dialog is a folder dialog found on a desktop: the program that shows it,
// what that program writes to standard error when it is canceled ("" where
// its status alone says so), what it writes there when it cannot be shown at
// all, and how it is run.
type Dialog struct {
	program      proc.Command
	canceledBy   string
	unshowableBy []string
	run          Runner
}

// Find is the folder dialog the desktop offers, and whether it offers one:
// osascript's choose folder on macOS; on Linux, only where a display is
// there to draw on, zenity's, else kdialog's, whichever is on PATH first in
// that order; and none on any other system.
func (d Desktop) Find() (Dialog, bool) {
	switch d.GOOS {
	case "darwin":
		return d.appleScript(), true
	case "linux":
		return d.linuxDialog()
	default:
		return Dialog{}, false
	}
}

// appleScript is osascript's choose folder, from /usr/bin rather than PATH,
// as macOS ships it there. It activates osascript itself first, so the dialog
// opens in front of the browser rather than behind it, and so the dialog is
// osascript's own: killing osascript closes it. Its error -1713, no user
// interaction allowed, is a Mac with no one at its screen, as over SSH.
func (d Desktop) appleScript() Dialog {
	return Dialog{
		program: proc.Command{
			Name: "osascript", Path: "/usr/bin/osascript",
			Args: []string{"-e", "activate", "-e", `POSIX path of (choose folder with prompt "` + prompt + `")`},
		},
		canceledBy:   "(-128)",
		unshowableBy: []string{"(-1713)"},
		run:          d.Run,
	}
}

// linuxDialog is zenity's directory selection, else kdialog's, where a
// display is there to draw it on.
func (d Desktop) linuxDialog() (Dialog, bool) {
	if d.Getenv("DISPLAY") == "" && d.Getenv("WAYLAND_DISPLAY") == "" {
		return Dialog{}, false
	}

	zenity, err := d.LookPath("zenity")
	if err == nil {
		return d.zenity(zenity), true
	}

	kdialog, err := d.LookPath("kdialog")
	if err == nil {
		return d.kdialog(kdialog), true
	}

	return Dialog{}, false
}

// zenity is zenity's directory selection, at path, which its status alone
// says was canceled. GTK, failing to open the display, exits with the same
// status a Cancel does, so its words on standard error tell the two apart:
// GTK 3's, then GTK 4's.
func (d Desktop) zenity(path string) Dialog {
	return Dialog{
		program: proc.Command{
			Name: "zenity", Path: path, Args: []string{"--file-selection", "--directory", "--title=" + prompt},
		},
		canceledBy:   "",
		unshowableBy: []string{"cannot open display", "Failed to open display"},
		run:          d.Run,
	}
}

// kdialog is kdialog's directory selection, at path, which its status alone
// says was canceled. Qt, failing to reach the display, aborts rather than
// exits, which is a failure as it stands.
func (d Desktop) kdialog(path string) Dialog {
	return Dialog{
		program: proc.Command{
			Name: "kdialog", Path: path, Args: []string{"--getexistingdirectory", "--title", prompt},
		},
		canceledBy:   "",
		unshowableBy: nil,
		run:          d.Run,
	}
}

// Choose opens the dialog under ctx, waits for it to close, and answers the
// folder chosen in it, as an absolute path; ErrNothingChosen when it was
// closed with none, and ErrCannotShow when the desktop could not show it.
// The dialog closes when ctx ends, killed with its program.
func (d Dialog) Choose(ctx context.Context) (string, error) {
	output, err := d.run(ctx, d.program, nil)
	if d.unshowable(err) {
		return "", fmt.Errorf("%w: %s: %w", ErrCannotShow, d.program.Name, err)
	}

	if d.canceled(err) {
		return "", ErrNothingChosen
	}

	if err != nil {
		return "", fmt.Errorf("opening the folder dialog: %w", err)
	}

	chosen := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(chosen) {
		return "", fmt.Errorf("%w: %s", errNoFolder, d.program.Name)
	}

	return filepath.Clean(chosen), nil
}

// canceled reports a run that ended as the dialog's program ends when it is
// closed with nothing chosen.
func (d Dialog) canceled(err error) bool {
	status, stderr, exited := proc.Failure(err)

	return exited && status == canceledStatus && strings.Contains(stderr, d.canceledBy)
}

// unshowable reports a run that ended as the dialog's program ends when the
// desktop cannot show it.
func (d Dialog) unshowable(err error) bool {
	_, stderr, exited := proc.Failure(err)

	return exited && slices.ContainsFunc(d.unshowableBy, func(words string) bool {
		return strings.Contains(stderr, words)
	})
}

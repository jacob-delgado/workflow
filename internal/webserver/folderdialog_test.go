// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

// The desktop's own folder dialog, opened for the directory picker: the
// folder chosen, a dialog closed with none, a desktop with no dialog or one
// that cannot show it, a dialog that fails, and one its page leaves; and
// whether the health read says there is one.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// choosePath is the operation that opens the folder dialog.
const choosePath = "/api/directories/choose"

// errDialogBroke is a dialog's program that failed, naming a path of the
// machine, as a program's own words can.
var errDialogBroke = errors.New("opening the folder dialog: zenity: exit status 255: /home/ana/.cache unreadable")

// choosing is deps whose desktop's dialog answers chosen and err, under a
// home of /home/ana.
func choosing(chosen string, err error) webserver.Deps {
	deps := webtest.FilledDeps()
	deps.Repositories.Home = "/home/ana"
	deps.Repositories.ChooseFolder = func(context.Context) (string, error) { return chosen, err }

	return deps
}

func TestChoosingAFolderAnswersTheFolderChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, choosing("/home/ana/src/web", nil), config.Default())

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, choosePath, "")

	// Assert
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	chosen := webtest.Decode[api.ChosenFolder](t, recorder)
	if chosen.Dir != "/home/ana/src/web" || chosen.Shown != "~/src/web" {
		t.Errorf("chose %+v, want /home/ana/src/web shown as ~/src/web", chosen)
	}
}

func TestAFolderDialogClosedWithNothingChosenAnswersNoContent(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, choosing("", folderdialog.ErrNothingChosen), config.Default())

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, choosePath, "")

	// Assert
	if recorder.Code != http.StatusNoContent || recorder.Body.Len() != 0 {
		t.Errorf("answered %d %q, want 204 with nothing: a dialog closed is no failure",
			recorder.Code, recorder.Body.String())
	}
}

func TestChoosingAFolderIsRefusedWhereTheDesktopHasNoDialog(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, webtest.FilledDeps(), config.Default())

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, choosePath, "")

	// Assert
	failure := assertProblem(t, recorder, http.StatusUnprocessableEntity, "no folder dialog")
	if failure.Code != api.ProblemCodeUnprocessable {
		t.Errorf("code = %s, want unprocessable", failure.Code)
	}
}

func TestChoosingAFolderIsRefusedWhereTheDesktopCannotShowItsDialog(t *testing.T) {
	t.Parallel()

	// Arrange
	var heard []error

	deps := choosing("", fmt.Errorf("%w: osascript", folderdialog.ErrCannotShow))
	deps.Unexpected = func(_ config.Config, err error) { heard = append(heard, err) }

	// Act
	recorder := webtest.Send(t, webtest.Serve(t, deps, config.Default()), http.MethodPost, choosePath, "")

	// Assert
	failure := assertProblem(t, recorder, http.StatusUnprocessableEntity, "cannot show")
	if failure.Code != api.ProblemCodeUnprocessable || len(heard) != 0 {
		t.Errorf("code = %s, heard %v; want unprocessable, heard by nothing: trying again cannot open it",
			failure.Code, heard)
	}
}

func TestAFolderDialogThatFailsIsHeardAndNotRepeated(t *testing.T) {
	t.Parallel()

	// Arrange
	var heard []string

	deps := choosing("", errDialogBroke)
	deps.Unexpected = func(_ config.Config, err error) { heard = append(heard, err.Error()) }

	// Act
	recorder := webtest.Send(t, webtest.Serve(t, deps, config.Default()), http.MethodPost, choosePath, "")

	// Assert
	failure := assertProblem(t, recorder, http.StatusInternalServerError, "try again")
	if strings.Contains(failure.Detail, "/home/ana") || strings.Contains(failure.Detail, "zenity") {
		t.Errorf("detail = %q, want neither the program's words nor its path", failure.Detail)
	}

	if len(heard) != 1 || heard[0] != errDialogBroke.Error() {
		t.Errorf("Unexpected heard %q, want the dialog's own failure once", heard)
	}
}

func TestAFolderDialogClosesWhenItsPageLeaves(t *testing.T) {
	t.Parallel()

	// Arrange
	held, deps := webtest.NewHeldUntilEnded(), webtest.FilledDeps()
	deps.Repositories.ChooseFolder = func(ctx context.Context) (string, error) { return "", held.Wait(ctx) }
	ctx, leave := context.WithCancel(t.Context())
	answered := webtest.Asking(ctx, webtest.Serve(t, deps, config.Default()), http.MethodPost, choosePath)

	<-held.Entered

	// Act
	leave()

	// Assert
	err := held.EndedWith(t)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the dialog's context ended with %v, want it canceled once its page left, closing the dialog", err)
	}

	<-answered
}

func TestHealthSaysWhetherThereIsAFolderDialog(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		deps   webserver.Deps
		dryRun bool
		want   bool
	}{
		"a desktop with one":             {deps: choosing("/home/ana", nil), want: true},
		"a desktop with none":            {deps: webtest.FilledDeps(), want: false},
		"one, under --dry-run, refusing": {deps: choosing("/home/ana", nil), dryRun: true, want: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			handler := webtest.ServeWith(t, tt.deps, config.Default(), webserver.Info{DryRun: tt.dryRun})

			// Act
			recorder := webtest.Get(t, handler, "/api/health")

			// Assert
			if health := webtest.Decode[api.Health](t, recorder); health.FolderDialog != tt.want {
				t.Errorf("folder_dialog = %v, want %v", health.FolderDialog, tt.want)
			}
		})
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/folderdialog"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

var (
	// errNoFolderDialog is a folder dialog asked of a desktop that offers none.
	errNoFolderDialog = errors.New("this desktop has no folder dialog; go to the directory from the list instead")
	// errFolderDialogUnshown is a folder dialog its desktop could not show.
	errFolderDialogUnshown = errors.New("this desktop cannot show its folder dialog: it has no display " +
		"workflow can reach, or no one at its screen; go to the directory from the list instead")
)

// ChooseFolder opens the desktop's own folder dialog under the request's
// context, which ends with its page, and answers the folder chosen in it, or
// no content for a dialog closed with none. A desktop that cannot show its
// dialog is refused as one with none is, since trying again cannot open it. A
// dialog that fails otherwise is left to the internal problem, its cause
// heard by Unexpected, as an unexplained git failure is: the program's words
// can name a path of the machine, and the page can only try again or go on
// with its list.
func (s *server) ChooseFolder(
	ctx context.Context, _ api.ChooseFolderRequestObject,
) (api.ChooseFolderResponseObject, error) {
	choose := s.deps.Repositories.ChooseFolder
	if choose == nil {
		return api.ChooseFolder422ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeUnprocessable, errNoFolderDialog.Error())), nil
	}

	dir, err := choose(ctx)

	switch {
	case errors.Is(err, folderdialog.ErrNothingChosen):
		return api.ChooseFolder204Response{}, nil
	case errors.Is(err, folderdialog.ErrCannotShow):
		return api.ChooseFolder422ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeUnprocessable, errFolderDialogUnshown.Error())), nil
	case err != nil:
		return problem.Answer[api.ChooseFolderdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.ChooseFolder200JSONResponse{Dir: dir, Shown: workdirs.Shown(dir, s.deps.Repositories.Home)}, nil
}

// folderDialogOffered reports whether ChooseFolder can open a dialog: the
// desktop offers one, and the run is no dry run, which refuses every write.
func (s *server) folderDialogOffered() bool {
	return s.deps.Repositories.ChooseFolder != nil && !s.info.DryRun
}

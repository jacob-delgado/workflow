// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/report"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// errSwitchRefused is git declining the switch. Its own words stay off the
// wire: in a partial clone a switch fetches the files the branch needs, and a
// fetch that fails names the remote.
var errSwitchRefused = errors.New("git refused the switch")

// Checkout switches the working tree to the requested branch. It refuses a dirty
// tree with 409 so a switch never carries work in progress onto another branch,
// answers a branch git would not switch to with 422, saying how to see git's
// reason, and a working tree it cannot read as fault classifies it. On success
// it returns the branch now in effect, or the requested branch by its name
// alone when it cannot be read back; the event stream re-pushes the rest of the
// state.
func (s *server) Checkout(
	ctx context.Context, request api.CheckoutRequestObject,
) (api.CheckoutResponseObject, error) {
	if s.deps.Git.Checkout == nil || s.deps.Git.Branch == nil {
		return unprocessable("checking out is not available"), nil
	}

	branch, err := s.switchTo(ctx, request.Body.Branch)

	switch {
	case err == nil:
		return api.Checkout200JSONResponse(report.Branch(branch)), nil
	case errors.Is(err, loop.ErrDirtyTree):
		return api.Checkout409ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeConflict, loop.ErrDirtyTree.Error())), nil
	case errors.Is(err, errSwitchRefused):
		return unprocessable("git would not switch to " + request.Body.Branch +
			"; switch from a terminal to see git's reason"), nil
	default:
		return problem.Answer[api.CheckoutdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}
}

// switchTo refuses a dirty working tree, then checks out name and returns the
// branch now in effect. It takes its place in the index's queue, so it waits
// for a git run, which works over the tree it started on, clean or not.
func (s *server) switchTo(ctx context.Context, name string) (gitrepo.Branch, error) {
	s.indexWrites.Lock()
	defer s.indexWrites.Unlock()

	err := s.refuseADirtyTree(ctx)
	if err != nil {
		return gitrepo.Branch{}, err
	}

	err = s.deps.Git.Checkout(ctx, name)
	if err != nil {
		return gitrepo.Branch{}, fmt.Errorf("%w: checking out %s: %w", errSwitchRefused, name, err)
	}

	return s.branchAfter(ctx, gitrepo.Branch{Name: name}), nil
}

// refuseADirtyTree refuses a tree that carries any change, so a switch never
// moves uncommitted work onto another branch. A missing changes seam reads as
// clean rather than blocking the switch.
func (s *server) refuseADirtyTree(ctx context.Context) error {
	if s.deps.Git.Changes == nil {
		return nil
	}

	changes, err := s.deps.Git.Changes(ctx)
	if err != nil {
		return err
	}

	return loop.RefuseDirty(changes)
}

// unprocessable is the 422 response for a checkout the server will not attempt.
func unprocessable(message string) api.Checkout422ApplicationProblemPlusJSONResponse {
	return api.Checkout422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable, message))
}

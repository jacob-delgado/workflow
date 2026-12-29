// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/loop"
)

// Pull is a pull request in the API's shape.
func Pull(pull forge.PullRequest) api.PullRequest {
	return api.PullRequest{
		Number:           pull.Number,
		URL:              pull.URL,
		Title:            pull.Title,
		State:            pullState(pull.State),
		Draft:            pull.Draft,
		Approvals:        pull.Approvals,
		ChangesRequested: pull.ChangesRequested,
		Mergeable:        mergeable(pull.Mergeable),
	}
}

// pullState maps where a pull request stands onto its wire word. A map, so
// exhaustive keeps it complete.
func pullState(state forge.PullState) api.PullRequestState {
	return map[forge.PullState]api.PullRequestState{
		forge.StateOpen:    api.PullRequestStateOpen,
		forge.StateMerging: api.PullRequestStateMerging,
		forge.StateMerged:  api.PullRequestStateMerged,
		forge.StateClosed:  api.PullRequestStateClosed,
	}[state]
}

// mergeable maps the forge's mergeability onto its wire word.
func mergeable(state forge.Mergeability) api.PullRequestMergeable {
	return map[forge.Mergeability]api.PullRequestMergeable{
		forge.MergeUnknown:   api.PullRequestMergeableUnknown,
		forge.MergeClean:     api.PullRequestMergeableClean,
		forge.MergeConflicts: api.PullRequestMergeableConflicts,
	}[state]
}

// CI is a CI result and its checks in the API's shape.
func CI(status forge.CI) api.CI {
	checks := make([]api.Check, 0, len(status.Checks))
	for _, check := range status.Checks {
		checks = append(checks, api.Check{
			Name: check.Name, State: CIState(check.State), URL: check.URL,
			ID: Optional(check.ID), Stage: Optional(check.Stage), Reason: Optional(check.Reason),
			LogAvailable: OptionalTrue(check.LogAvailable),
		})
	}

	return api.CI{
		State:  CIState(status.State),
		Total:  status.Total,
		Done:   status.Done,
		Failed: status.Failed,
		Checks: checks,
	}
}

// CIState is the forge's CI state as the API writes it, in the forge's own
// word for it.
func CIState(state forge.CIState) api.CIState {
	return api.CIState(state.Word())
}

// ReviewRead is what one read of the forge found for a branch: whether it has
// a pull request, which one, and its CI where that was read, nil where it was
// not.
type ReviewRead struct {
	Found bool
	Pull  forge.PullRequest
	CI    *forge.CI
}

// Review is read in the API's shape: the pull request where one was found,
// with its CI where that was read, announced none. What only the server knows
// of it — whether the store holds an announcement of it, the issue it is for,
// a CI read that failed, why its branch cannot be finished — is the server's
// to add.
func Review(read ReviewRead) api.Review {
	review := api.Review{Found: read.Found, Announced: api.ReviewAnnouncedNone}
	if !read.Found {
		return review
	}

	pull := Pull(read.Pull)
	review.Pull = &pull

	if read.CI != nil {
		ci := CI(*read.CI)
		review.Ci = &ci
	}

	return review
}

// OptionalTrue is a flag the wire leaves out when it is false.
func OptionalTrue(flag bool) *bool {
	if !flag {
		return nil
	}

	return &flag
}

// Announced is how a pull request stands, announced, as a review says it:
// posted, its post confirmed; unconfirmed, a post begun and never
// confirmed; or none. A surface that could not read the store says unknown
// itself.
func Announced(standing loop.Standing) api.ReviewAnnounced {
	return map[loop.Standing]api.ReviewAnnounced{
		loop.StandingNone:        api.ReviewAnnouncedNone,
		loop.StandingPosted:      api.ReviewAnnouncedPosted,
		loop.StandingUnconfirmed: api.ReviewAnnouncedUnconfirmed,
	}[standing]
}

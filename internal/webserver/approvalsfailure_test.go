// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/store"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

func TestAnAgentsWriteTheStoreCannotParkIsAFault(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{})
	deps.Store.Parking.Park = func(context.Context, store.PendingWrite) (store.PendingWrite, error) {
		return store.PendingWrite{}, webtest.ErrSeam
	}
	agent, _ := servedTo(t, deps)

	// Act
	recorder := postAnnounce(t, agent, map[string]string{channelField: slackChannel})

	// Assert
	if recorder.Code < http.StatusInternalServerError {
		t.Errorf("status = %d, want the store's failure answered as a fault: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAnAgentsWriteWithNoStoreReachedIsNotGranted(t *testing.T) {
	t.Parallel()

	// Arrange
	made := &sent{}
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), made)
	deps.Store.Parking.Park = nil
	agent, _ := servedTo(t, deps)

	// Act
	recorder := postAnnounce(t, agent, map[string]string{channelField: slackChannel})

	// Assert
	refused := assertProblem(t, recorder, http.StatusForbidden, "only the owner")
	if refused.Code != api.ProblemCodeNotGranted || made.count() != 0 {
		t.Errorf("problem = %+v, posted %q; want not_granted and nothing posted", refused, made.posts)
	}
}

func TestTheWritesWaitingThatCannotBeReadAreAFault(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{})
	deps.Store.Parking.Waiting = func(context.Context) ([]store.PendingWrite, error) { return nil, webtest.ErrSeam }
	agent, _ := servedTo(t, deps)

	// Act
	recorder := webtest.Get(t, agent, approvalsAt)

	// Assert
	if recorder.Code < http.StatusInternalServerError {
		t.Errorf("status = %d, want the store's failure answered as a fault: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAParkedWriteThatCannotBeReadIsAFault(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{})
	deps.Store.Parking.Parked = func(context.Context, string) (store.PendingWrite, bool, error) {
		return store.PendingWrite{}, false, webtest.ErrSeam
	}
	agent, _ := servedTo(t, deps)

	// Act
	recorder := webtest.Get(t, agent, approvalsAt+"/K7QF2M9XWA")

	// Assert
	if recorder.Code < http.StatusInternalServerError {
		t.Errorf("status = %d, want the store's failure answered as a fault: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAParkedWriteWithNoStoreReachedIsNotFound(t *testing.T) {
	t.Parallel()

	// Arrange
	deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{})
	deps.Store.Parking.Parked = nil
	agent, _ := servedTo(t, deps)

	// Act
	recorder := webtest.Get(t, agent, approvalsAt+"/K7QF2M9XWA")

	// Assert
	assertProblem(t, recorder, http.StatusNotFound, "no write waits")
}

func TestARejectionOfAWriteNoOneParkedIsNotFound(t *testing.T) {
	t.Parallel()

	// Arrange
	agent, sessions := servedTo(t, parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{}))

	// Act
	recorder := webtest.Send(t, asOwner(t, agent, sessions), http.MethodPost, approvalsAt+"/K7QF2M9XWA/reject", "")

	// Assert
	assertProblem(t, recorder, http.StatusNotFound, "no write waits")
}

func TestAnAgentsSummaryWithNowhereToPostIsRefusedBeforeItParks(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := store.New(t.TempDir(), store.ModeWrites)
	deps := parkingDeps(kept, &sent{})
	deps.Messaging.Post = nil
	agent, sessions := servedTo(t, deps)

	// Act
	recorder := postActivity(t, agent, tuesdaysSummary())

	// Assert
	assertProblem(t, recorder, http.StatusUnprocessableEntity, "not available")

	if waiting := parkedOn(t, asOwner(t, agent, sessions)); len(waiting) != 0 {
		t.Errorf("waiting = %+v, want nothing parked", waiting)
	}
}

func TestAnAgentsSummaryOrMergeTheStoreCannotParkIsAFault(t *testing.T) {
	t.Parallel()

	for name, ask := range map[string]func(t *testing.T, agent http.Handler) int{
		"a Summary": func(t *testing.T, agent http.Handler) int {
			t.Helper()

			return postActivity(t, agent, tuesdaysSummary()).Code
		},
		"a merge": func(t *testing.T, agent http.Handler) int {
			t.Helper()

			return webtest.Send(t, agent, http.MethodPost, mergeAt, bySquash).Code
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := parkingDeps(store.New(t.TempDir(), store.ModeWrites), &sent{})
			deps.Store.Parking.Park = func(context.Context, store.PendingWrite) (store.PendingWrite, error) {
				return store.PendingWrite{}, webtest.ErrSeam
			}
			agent, _ := servedTo(t, deps)

			// Act
			status := ask(t, agent)

			// Assert
			if status < http.StatusInternalServerError {
				t.Errorf("status = %d, want the store's failure answered as a fault", status)
			}
		})
	}
}

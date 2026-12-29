// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
)

func TestAnAgentSessionsCallerAdmitsOnlyTheIssuesItWasHanded(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{
		Name: agentName, Tier: tier.Notify, Bounds: tier.Bounds{Projects: []string{"ABC"}, ForgeIssues: false},
	})
	ops := &operations{}

	// Act
	recorder := notifyWrite().asAgent(handed).send(t, serveAgents(t, sessions, ops))

	// Assert
	caller := ops.caller.Load()
	if recorder.Code != http.StatusOK || caller == nil {
		t.Fatalf("status = %d, caller %v; want the write handed to the server", recorder.Code, caller)
	}

	if caller.Admits("ABC-1") != nil || !errors.Is(caller.Admits("OTHER-1"), tier.ErrOutsideProjects) ||
		!errors.Is(caller.Admits("42"), tier.ErrForgeIssuesNotGiven) {
		t.Errorf("the agent session's caller admitted ABC-1 %v, OTHER-1 %v, 42 %v; want ABC-1 alone",
			caller.Admits("ABC-1"), caller.Admits("OTHER-1"), caller.Admits("42"))
	}
}

func TestACallerWithNoAgentSessionAdmitsEveryIssue(t *testing.T) {
	t.Parallel()

	// Act
	err := edge.CallerOf(t.Context()).Admits("OTHER-1")
	// Assert
	if err != nil {
		t.Errorf("a caller with no agent session admitted OTHER-1 %v, want every issue", err)
	}
}

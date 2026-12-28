// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge_test

import (
	"bytes"
	"net/http"
	"testing"

	apispec "github.com/jacob-delgado/workflow/api"
	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
)

// contractPath is where the API's contract is served.
const contractPath = "/api/openapi.yaml"

func TestTheContractIsServedAsEmbedded(t *testing.T) {
	t.Parallel()

	// Arrange
	ops := &operations{}
	handler := serveOver(t, ops)

	// Act
	recorder := get(t, handler, contractPath)

	// Assert
	if recorder.Code != http.StatusOK || !bytes.Equal(recorder.Body.Bytes(), apispec.Spec) {
		t.Fatalf("status = %d with %d bytes, want 200 and the %d embedded", recorder.Code, recorder.Body.Len(),
			len(apispec.Spec))
	}

	if got := recorder.Header().Get("Content-Type"); got != "application/yaml" {
		t.Errorf("Content-Type = %q, want application/yaml", got)
	}

	if ops.reached.Load() != 0 {
		t.Error("the contract's read reached the server, want the boundary to answer it")
	}
}

func TestTheContractIsRefusedWithoutASession(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := serveBare(t, edge.NewSession(), &operations{})

	// Act
	recorder := get(t, handler, contractPath)

	// Assert
	if recorder.Code != http.StatusUnauthorized || decode[api.Problem](t, recorder).Code != api.ProblemCodeUnauthorized {
		t.Errorf("status = %d, want 401 unauthorized: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAnAgentSessionGrantedReadReadsTheContract(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Read})
	handler := serveAgents(t, sessions, &operations{})

	// Act
	recorder := call{method: http.MethodGet, target: contractPath}.asAgent(handed).send(t, handler)

	// Assert
	if recorder.Code != http.StatusOK || !bytes.Equal(recorder.Body.Bytes(), apispec.Spec) {
		t.Errorf("status = %d, want 200 and the contract", recorder.Code)
	}
}

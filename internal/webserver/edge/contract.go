// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge

import (
	"net/http"

	apispec "github.com/jacob-delgado/workflow/api"
)

// contractPath is where the boundary serves the contract it checks every
// request against, to a request presenting a session.
const contractPath = "/api/openapi.yaml"

// serveContract is an OperationServer answering the contract itself, as it
// was built into the run: the document every request is checked against, so
// a program handed an agent session reads what it may ask from the server it
// asks.
func serveContract(writer http.ResponseWriter, _ *http.Request, _ Operation) {
	writer.Header().Set("Content-Type", "application/yaml")
	writer.WriteHeader(http.StatusOK)

	// The answer is already under way; a client gone mid-write has nothing
	// left to be told.
	_, _ = writer.Write(apispec.Spec)
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	apispec "github.com/jacob-delgado/workflow/api"
	"github.com/jacob-delgado/workflow/internal/tier"
)

// tierExtension is where the contract names an operation's tier.
const tierExtension = "x-tier"

// contractOperation is one operation of the contract: its method, its id,
// the tier it names, and the security requirements it asks a request to
// meet, its own or the contract's.
type contractOperation struct {
	method, id string
	named      any
	security   openapi3.SecurityRequirements
}

// contractOperations is every operation of the embedded contract.
func contractOperations(t *testing.T) []contractOperation {
	t.Helper()

	doc, err := openapi3.NewLoader().LoadFromData(apispec.Spec)
	if err != nil {
		t.Fatalf("loading the contract: %v", err)
	}

	var operations []contractOperation

	for _, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			security := doc.Security
			if operation.Security != nil {
				security = *operation.Security
			}

			operations = append(operations, contractOperation{
				method: method, id: operation.OperationID, named: operation.Extensions[tierExtension],
				security: security,
			})
		}
	}

	if len(operations) == 0 {
		t.Fatal("the contract has no operations")
	}

	return operations
}

func TestEveryWriteOperationOfTheContractIsAKnownWrite(t *testing.T) {
	t.Parallel()

	// Arrange
	known := tier.Writes()

	// Act
	operations := contractOperations(t)

	// Assert
	for _, operation := range operations {
		if operation.method != http.MethodGet && !slices.Contains(known, tier.Write(operation.id)) {
			t.Errorf("%s %s is a write tier does not name", operation.method, operation.id)
		}
	}
}

func TestEveryOperationsTierIsItsWritesTier(t *testing.T) {
	t.Parallel()

	// Act
	operations := contractOperations(t)

	// Assert
	for _, operation := range operations {
		want := tier.NoWrite.Tier()
		if operation.method != http.MethodGet {
			want = tier.Write(operation.id).Tier()
		}

		if operation.named != want.String() {
			t.Errorf("%s names x-tier %v, want %v", operation.id, operation.named, want)
		}
	}
}

func TestAReadAloneIsTieredRead(t *testing.T) {
	t.Parallel()

	// Act
	operations := contractOperations(t)

	// Assert
	for _, operation := range operations {
		if read := operation.named == tier.Read.String(); read != (operation.method == http.MethodGet) {
			t.Errorf("%s %s names x-tier %v: a read, and a read alone, is tiered read",
				operation.method, operation.id, operation.named)
		}
	}
}

func TestEveryOperationOfTheContractAsksForASession(t *testing.T) {
	t.Parallel()

	// Act
	operations := contractOperations(t)

	// Assert
	for _, operation := range operations {
		// proveSession alone asks for none, by design: a page asks it before
		// it presents its session again, to learn the run that answers still
		// holds that session, and it answers only a proof keyed on the owner's.
		if operation.id == "proveSession" {
			continue
		}

		// An empty requirement admits a request that presents nothing: one
		// no grant would be checked against.
		if len(operation.security) == 0 || slices.ContainsFunc(operation.security,
			func(requirement openapi3.SecurityRequirement) bool { return len(requirement) == 0 }) {
			t.Errorf("%s %s admits a request that presents no session, want every operation to ask for one",
				operation.method, operation.id)
		}
	}
}

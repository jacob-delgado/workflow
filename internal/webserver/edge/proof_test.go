// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
)

// challenge is one a page might choose: sixteen bytes in lowercase hex.
const challenge = "00112233445566778899aabbccddeeff"

// proofOf is the proof of challenge the run holding token answers, as the
// page computes it to check.
func proofOf(token, challenge string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("workflow-session-proof:" + challenge))

	return hex.EncodeToString(mac.Sum(nil))
}

// A page whose stream dropped asks the run to prove it holds the session
// before presenting it again: the proof asks for none, reaches no server of
// a directory, and is answered by the run that holds it alone.
func TestTheProofIsTheSessionsAnswerToTheChallengeAskedWithoutIt(t *testing.T) {
	t.Parallel()

	// Arrange
	session := edge.NewSession()
	ops := &operations{}
	handler := serveBare(t, session, ops)

	// Act
	recorder := call{method: http.MethodGet, target: "/api/proof?challenge=" + challenge}.send(t, handler)

	// Assert
	if recorder.Code != http.StatusOK || ops.reached.Load() != 0 {
		t.Fatalf("status = %d, server reached %d times; want 200 from the boundary alone, body %q",
			recorder.Code, ops.reached.Load(), recorder.Body.String())
	}

	if got := decode[api.Proof](t, recorder).Proof; got != proofOf(sessionToken(t, session), challenge) {
		t.Errorf("proof = %q, want the session's HMAC of the challenge", got)
	}

	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

func TestTheProofRefusesAChallengeNotShapedAsOne(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := serveBare(t, edge.NewSession(), &operations{})

	// Act
	recorder := call{method: http.MethodGet, target: "/api/proof?challenge=short"}.send(t, handler)

	// Assert
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for a challenge the contract refuses", recorder.Code)
	}
}

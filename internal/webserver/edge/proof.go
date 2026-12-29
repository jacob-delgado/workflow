// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/jacob-delgado/workflow/internal/api"
)

// proofContext keeps a proof of the session from serving as one of anything
// else keyed with it.
const proofContext = "workflow-session-proof:"

// prove answers the contract's proveSession: the session's HMAC of the
// challenge the page chose, so a page whose event stream dropped learns that
// the run holding its address is the one that made its session before it
// presents the session again. Whatever listens at the address once the run
// stops never saw the session, so it cannot answer one; a challenge chosen
// afresh each time makes an answer seen before worth nothing.
func (s Session) prove(writer http.ResponseWriter, request *http.Request, _ Operation) {
	mac := hmac.New(sha256.New, []byte(s.token))
	mac.Write([]byte(proofContext + request.URL.Query().Get("challenge")))

	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")

	// A page gone before its proof is written has no one left to tell.
	_ = json.NewEncoder(writer).Encode( //nolint:errchkjson // the api types marshal cleanly
		api.Proof{Proof: hex.EncodeToString(mac.Sum(nil))},
	)
}

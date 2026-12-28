// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package httpx_test

import (
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// credentialedMode is the environment variable that turns this test binary
// into the child TestClientWritesNoCredentialUnderHTTP2Debug starts, naming
// the address it sends its credentialed request to: net/http reads GODEBUG
// once, as the process starts, so only a process started with it set shows
// what the setting makes a Client write.
const credentialedMode = "WORKFLOW_HTTPX_CREDENTIALED_TO"

// childCredential is the credential the child sends, which nothing it writes
// may hold.
const childCredential = "Bearer child-credential-never-logged"

// TestMain makes this test binary the child a test starts when
// credentialedMode is set, and otherwise runs the tests. The child is
// dispatched here rather than from a test function, so it never shows up as
// a test that asserts nothing.
func TestMain(m *testing.M) {
	address := os.Getenv(credentialedMode)
	if address != "" {
		// Exits by itself: gobco rewrites an os.Exit written in TestMain to
		// save its counters, which the child would otherwise race to
		// overwrite.
		sendCredentialed(address)
	}

	os.Exit(m.Run())
}

// sendCredentialed is the child: it sends one request carrying
// childCredential to address through a Client, and exits 0 when it was
// answered with 204.
func sendCredentialed(address string) {
	//nolint:noctx // the child's whole life is this one request.
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	request.Header.Set("Authorization", childCredential)

	response, err := httpx.Client(10 * time.Second).Do(request)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	_ = response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		fmt.Fprintln(os.Stderr, response.Status)
		os.Exit(1)
	}

	os.Exit(0)
}

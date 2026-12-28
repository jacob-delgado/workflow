// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// What the root's help says of setting workflow up.

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

func TestRootHelpKeepsTheSlackWebhookInTheKeychain(t *testing.T) {
	t.Parallel()

	// Act
	output, err := clitest.Run(t, t.TempDir(), "--help")
	// Assert
	if err != nil {
		t.Fatalf("--help: %v", err)
	}

	_, steps, _ := strings.Cut(output, "Slack incoming webhook")
	steps, _, _ = strings.Cut(steps, "Slack user token")

	if !strings.Contains(steps, `"workflow secret set webhook`) || !strings.Contains(steps, "messaging.webhook ") {
		t.Errorf("the Slack webhook's steps do not keep it in the keychain by name:\n%s", steps)
	}
}

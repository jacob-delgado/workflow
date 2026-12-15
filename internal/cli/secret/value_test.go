// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret_test

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// cannotBeKept is how a value no keychain item keeps is refused.
const cannotBeKept = "cannot be kept"

func TestSecretSetRefusesABadValue(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		platform func(*keyring) keychain.Platform
		value    string
		refusal  string
	}{
		{name: "empty", platform: onMacOS, value: "", refusal: cannotBeKept},
		{name: "a line break alone", platform: onLinux, value: "\n", refusal: cannotBeKept},
		{name: "a line break inside", platform: onMacOS, value: "jira\ntoken", refusal: cannotBeKept},
		{name: "a carriage return inside", platform: onLinux, value: "jira\rtoken", refusal: cannotBeKept},
		{name: "a NUL byte inside", platform: onMacOS, value: "jira\x00token", refusal: cannotBeKept},
		{
			name: "past security's line once quoted", platform: onMacOS, value: strings.Repeat(`"`, 2100),
			refusal: "cannot be handed to the keychain on one line",
		},
		{name: "past secret-tool's 8192 bytes", platform: onLinux, value: strings.Repeat("x", 8193), refusal: cannotBeKept},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			kept := newKeyring()
			where := homeWithJira(t, tt.platform(kept))

			// Act
			printed, err := clitest.RunStreamsAt(t, where, piped(tt.value), "secret", "set", "jira")

			// Assert
			wantExit(t, err, 2)

			if kept.storedJira() {
				t.Error("the keychain was handed the value it should have refused")
			}

			if !strings.Contains(printed.Stderr, tt.refusal) {
				t.Errorf("stderr = %q, want the value refused as one that %s", printed.Stderr, tt.refusal)
			}

			if strings.TrimSpace(tt.value) != "" && strings.Contains(printed.Stderr, tt.value) {
				t.Errorf("stderr carried the value refused: %q", printed.Stderr)
			}
		})
	}
}

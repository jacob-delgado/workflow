// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Where a keychain keeps credentials, the forge token is the keychain item
// for the forge's host alone, and each run warns once of every other source
// of one: a variable and forge.token. forge.cli is no such source, gh or glab
// carrying the requests with their own login, and is not warned of.

import (
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

func TestEachForgeSourceTheKeychainIgnoresIsWarnedOfOnce(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(newSecurity())}
	clitest.WriteFile(t, where.Home, `{"forge": {"token": "file-forge-token-2222", "cli": true}}`)
	clitest.SetVariable(t, "GITHUB_TOKEN", "variable-forge-token-1111")

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	for _, warning := range []string{
		"$GITHUB_TOKEN in the environment is ignored", "forge.token in ~/.workflow.json is ignored",
	} {
		if err != nil || strings.Count(printed.Stderr, warning) != 1 {
			t.Errorf("config show = %v, stderr %q; want %q once", err, printed.Stderr, warning)
		}
	}

	if strings.Contains(printed.Stderr, "forge.cli") {
		t.Errorf("stderr %q warns of forge.cli, which carries no credential", printed.Stderr)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, "forge-token") {
		t.Errorf("the output holds a token:\n%s", printed.Stdout+printed.Stderr)
	}
}

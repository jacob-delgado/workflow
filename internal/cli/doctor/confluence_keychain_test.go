// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

// Where a keychain keeps credentials, doctor lists a Confluence token the
// files hold as ignored, with how to keep it, and never its value.

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
)

// confluenceSecret is the Confluence token the home file holds.
const confluenceSecret = "confluence-test-token-not-real"

// confluenceIgnoringPlace is a place on macOS whose home file holds a
// Confluence token and the variable it may be read from.
func confluenceIgnoringPlace(t *testing.T) clitest.Place {
	t.Helper()

	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"confluence": {"base_url": "https://wiki.example.com", "token": "`+
		confluenceSecret+`", "token_env": "WIKI_TOKEN"}}`)

	return clitest.Place{Dir: t.TempDir(), Home: home, Keychain: macOS(t)}
}

func TestDoctorListsAnIgnoredConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	where := confluenceIgnoringPlace(t)

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), doctorCommand)

	// Assert
	fix := "  Keep it with `workflow secret set confluence`, then remove it from there."
	want := []string{
		"confluence.token in ~/.workflow.json", fix,
		"confluence.token_env in ~/.workflow.json", fix,
	}

	if got := ignoredLines(printed.Stdout); !slices.Equal(got, want) {
		t.Errorf("Ignored: %q\nwant     %q\n%s", got, want, printed.Stdout)
	}

	if everything := printed.Stdout + printed.Stderr; strings.Contains(everything, confluenceSecret) {
		t.Errorf("doctor showed the Confluence token:\n%s", everything)
	}
}

func TestDoctorJSONListsAnIgnoredConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	where := confluenceIgnoringPlace(t)

	// Act
	got, output := credentialsAsJSON(t, where)

	// Assert
	listed := make([]string, 0, len(got.Ignored))
	for _, source := range got.Ignored {
		listed = append(listed, source.What+": "+source.Fix)
	}

	fix := ": Keep it with `workflow secret set confluence`, then remove it from there."
	if want := []string{"confluence.token" + fix, "confluence.token_env" + fix}; !slices.Equal(listed, want) {
		t.Errorf("ignored = %q, want %q", listed, want)
	}

	if strings.Contains(output, confluenceSecret) {
		t.Errorf("doctor --json showed the Confluence token:\n%s", output)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"reflect"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// jiraCLIVariableSet is an environment setting jira-cli's token variable
// alone.
func jiraCLIVariableSet(name string) string {
	if name == "JIRA_API_TOKEN" {
		return "jira-cli-variable-token-4242"
	}

	return ""
}

func TestInTheEnvironmentListsJiraCLIsTokenVariableUnderAKeychain(t *testing.T) {
	t.Parallel()

	// Act
	ignored := credentials.InEnvironment(config.CredentialStoreSecretService, jiraCLIVariableSet)

	// Assert
	want := credentials.Ignored{{Where: credentials.WhereEnvironment, What: "$JIRA_API_TOKEN"}}
	if !reflect.DeepEqual(ignored, want) {
		t.Errorf("InEnvironment = %+v, want %+v", ignored, want)
	}
}

func TestInTheEnvironmentLeavesJiraCLIsTokenVariableToTheFiles(t *testing.T) {
	t.Parallel()

	// Act
	ignored := credentials.InEnvironment(config.CredentialStoreFiles, jiraCLIVariableSet)

	// Assert
	if len(ignored) != 0 {
		t.Errorf("InEnvironment = %+v, want none: with no keychain jira-cli's variable is read", ignored)
	}
}

func TestJiraCLIsTokenVariableIsKeptAsAJiraToken(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereEnvironment, What: "$JIRA_API_TOKEN"}

	// Act
	fix := source.Fix()

	// Assert
	if fix != "Keep it with `workflow secret set jira`, then unset it." {
		t.Errorf("Fix = %q, want it kept as the Jira token", fix)
	}
}

func TestJiraCLIsSourcesAreNamedForWhoseTheyAre(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		origin credentials.Origin
		want   string
	}{
		"the keyring item": {
			origin: credentials.Origin{Source: credentials.SourceJiraCLIKeyring}, want: "jira-cli's keyring item",
		},
		"the variable": {
			origin: credentials.Origin{Source: credentials.SourceJiraCLIVariable, Name: "JIRA_API_TOKEN"},
			want:   "jira-cli's JIRA_API_TOKEN environment variable",
		},
		"the .netrc": {
			origin: credentials.Origin{Source: credentials.SourceJiraCLINetrc, Name: "~/.netrc"},
			want:   "jira-cli's machine in ~/.netrc",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := tt.origin.String(); got != tt.want {
				t.Errorf("String = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEachSourceIsSpelledForDoctorsJSON(t *testing.T) {
	t.Parallel()

	cases := map[credentials.Source]string{
		credentials.SourceNone:            "none",
		credentials.SourceKeychainItem:    "keychain_item",
		credentials.SourceFile:            "file",
		credentials.SourceVariable:        "variable",
		credentials.SourceProgram:         "program",
		credentials.SourceJiraCLIKeyring:  "jira_cli_keyring",
		credentials.SourceJiraCLIVariable: "jira_cli_variable",
		credentials.SourceJiraCLINetrc:    "jira_cli_netrc",
	}

	for source, want := range cases {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := source.Spelled(); got != want {
				t.Errorf("Spelled = %q, want %q", got, want)
			}
		})
	}
}

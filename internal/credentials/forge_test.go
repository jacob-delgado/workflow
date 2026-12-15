// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
)

// forgeSourcesRepo is a repository's file keeping a forge token and routing
// the forge through its CLI, and another that turns the CLI off.
const (
	forgeSourcesRepo = `{"forge": {"kind": "github", "host": "github.example.com", "token": "forge-token-5678",
	  "cli": true}}`
	noForgeCLIHome = `{"forge": {"cli": false}}`
)

func TestApplyUnderTheKeychainIgnoresTheForgeTokenAndItsCLI(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, noForgeCLIHome, forgeSourcesRepo)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{
				{Where: credentials.WhereRepositoryFile, What: config.KeyForgeCLI},
				{Where: credentials.WhereRepositoryFile, What: config.KeyForgeToken},
			}
			if err != nil || !reflect.DeepEqual(ignored, want) {
				t.Errorf("Apply = %v, ignoring %+v; want %+v", err, ignored, want)
			}

			if forge := applied.Forge; forge.Token != "" || forge.Host != "github.example.com" {
				t.Errorf("Apply left %+v; want the host, no token", applied.Redacted().Forge)
			}
		})
	}
}

// tokensSet is an environment setting every forge token variable but one,
// which it sets empty, and nothing else.
func tokensSet(name string) string {
	if name == "GLAB_TOKEN" || !strings.HasSuffix(name, "_TOKEN") {
		return ""
	}

	return "token-of-" + name
}

func TestInTheEnvironmentListsEachForgeTokenVariableSet(t *testing.T) {
	t.Parallel()

	// Act
	ignored := credentials.InEnvironment(config.CredentialStoreMacOSKeychain, tokensSet)

	// Assert
	want := make(credentials.Ignored, 0, len(forge.TokenVariables()))
	for _, name := range []string{
		"GH_ENTERPRISE_TOKEN", "GH_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GITHUB_TOKEN", "GITLAB_TOKEN",
	} {
		want = append(want, credentials.IgnoredSource{Where: credentials.WhereEnvironment, What: "$" + name})
	}

	if !reflect.DeepEqual(ignored, want) {
		t.Errorf("InEnvironment = %+v, want %+v", ignored, want)
	}
}

func TestInTheEnvironmentListsNoForgeVariableUnderTheFiles(t *testing.T) {
	t.Parallel()

	// Act
	ignored := credentials.InEnvironment(config.CredentialStoreFiles, tokensSet)

	// Assert
	if len(ignored) != 0 {
		t.Errorf("InEnvironment = %+v, want none: the files read each", ignored)
	}
}

func TestAForgeTokenIsKeptWithSecretSetForge(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		source credentials.IgnoredSource
		then   string
	}{
		"a variable": {
			source: credentials.IgnoredSource{Where: credentials.WhereEnvironment, What: "$GITHUB_TOKEN"},
			then:   "Keep it with `workflow secret set forge`, then unset it.",
		},
		"the file's CLI, a switch and no credential": {
			source: credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyForgeCLI},
			then:   "Keep a token with `workflow secret set forge`, then turn it off there.",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			said := tt.source.Sentence(config.Files{Home: anasFile}, anasHome)

			// Assert
			if !strings.HasSuffix(said, tt.then) {
				t.Errorf("Sentence = %q, want it to end %q", said, tt.then)
			}
		})
	}
}

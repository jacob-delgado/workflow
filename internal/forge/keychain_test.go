// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/forge"
)

func TestTokenVariablesAreEveryVariableATokenIsReadFrom(t *testing.T) {
	t.Parallel()

	// Arrange
	read := map[string]bool{}
	hosts := map[forge.Kind]string{
		forge.KindGitHub: "github.example.com", forge.KindGitLab: "gitlab.example.com", forge.KindUnknown: "",
	}
	getenv := func(name string) string {
		read[name] = true

		return map[string]string{"GH_HOST": hosts[forge.KindGitHub], "GITLAB_HOST": hosts[forge.KindGitLab]}[name]
	}

	for kind, host := range map[forge.Kind]string{
		forge.KindGitHub: "github.com", forge.KindGitLab: gitlabHost, forge.KindUnknown: "",
	} {
		resolver := forge.Resolver{Getenv: getenv, Look: noProgram, Run: failing}
		_, _, _ = resolver.Resolve(t.Context(), kind, host)
		_, _, _ = resolver.Resolve(t.Context(), kind, hosts[kind])
	}

	// Act
	variables := forge.TokenVariables()

	// Assert
	for name := range read {
		if strings.HasSuffix(name, "_TOKEN") && !slices.Contains(variables, name) {
			t.Errorf("Resolve read %s, which TokenVariables %q leaves out", name, variables)
		}
	}

	if len(variables) != 6 {
		t.Errorf("TokenVariables = %q, want the six a token is read from", variables)
	}
}

func TestAHostIsNamedAsItIsCompared(t *testing.T) {
	t.Parallel()

	// Act
	name := forge.Hostname("https://Git.Example.com:8443/group")

	// Assert
	if name != onPremHost {
		t.Errorf("Hostname = %q, want the host lowercased, without its scheme, port or path", name)
	}
}

func TestAKeychainSourceSaysHowToKeepOneOrSignTheForgesCLIIn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		kind forge.Kind
		host string
		want string
	}{
		"GitHub's own host": {
			kind: forge.KindGitHub, host: githubHost,
			want: "keep one with `workflow secret set forge github.com`, or install gh and run `gh auth login`",
		},
		"GitLab's own host": {
			kind: forge.KindGitLab, host: "GitLab.com",
			want: "keep one with `workflow secret set forge gitlab.com`, or install glab and run `glab auth login`",
		},
		"a host of its own": {
			kind: forge.KindGitLab, host: "Git.Example.com:2222",
			want: "keep one with `workflow secret set forge git.example.com`, or install glab and run " +
				"`glab auth login --hostname git.example.com`",
		},
		"a forge with no CLI": {
			kind: forge.KindUnknown, host: "Git.Example.com",
			want: "keep one with `workflow secret set forge git.example.com`",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			said := forge.KeychainSource(tt.kind, tt.host)

			// Assert
			if said != tt.want {
				t.Errorf("KeychainSource = %q, want %q", said, tt.want)
			}
		})
	}
}

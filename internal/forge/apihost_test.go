// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/forge"
)

func TestAPIHostIsWhereEachForgeAnswersItsAPI(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		githubHost:     "api.github.com",
		"GitHub.com":   "api.github.com",
		"acme.ghe.com": "api.acme.ghe.com",
		onPremHost:     onPremHost,
		gitlabHost:     gitlabHost,
	}

	for host, want := range cases {
		t.Run(host, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := forge.APIHost(host); got != want {
				t.Errorf("APIHost(%q) = %q, want %q", host, got, want)
			}
		})
	}
}

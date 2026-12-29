// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tier_test

import (
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/tier"
)

func TestBoundsAdmitOnlyTheIssuesTheyGive(t *testing.T) {
	t.Parallel()

	const given = "ABC-1"

	abc := tier.Bounds{Projects: []string{"ABC"}}
	blank := tier.Bounds{Projects: []string{""}}
	forge := tier.Bounds{ForgeIssues: true}
	cases := map[string]struct {
		bounds tier.Bounds
		key    string
		want   error
	}{
		"an issue of a project given":     {bounds: abc, key: given, want: nil},
		"an issue of another project":     {bounds: abc, key: "OTHER-1", want: tier.ErrOutsideProjects},
		"a project named in part":         {bounds: abc, key: "AB-1", want: tier.ErrOutsideProjects},
		"no project given":                {bounds: tier.Bounds{}, key: given, want: tier.ErrOutsideProjects},
		"a key shaped like no issue's":    {bounds: blank, key: "-1", want: tier.ErrOutsideProjects},
		"a forge issue, given":            {bounds: forge, key: "42", want: nil},
		"a forge issue by its hash":       {bounds: forge, key: "#42", want: nil},
		"a forge issue, not given":        {bounds: abc, key: "42", want: tier.ErrForgeIssuesNotGiven},
		"a Jira issue where only forge's": {bounds: forge, key: given, want: tier.ErrOutsideProjects},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			err := tt.bounds.Admits(tt.key)

			// Assert
			if !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
				t.Errorf("Admits(%q) = %v, want %v", tt.key, err, tt.want)
			}
		})
	}
}

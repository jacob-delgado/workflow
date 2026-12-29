// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package seams_test

import (
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/seams"
)

// errRefused is a write the tracker refused.
var errRefused = errors.New("the tracker refused")

func TestAWriteIsDoneUnlessItFailed(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		err  error
		want seams.Outcome
	}{
		"returned nothing":   {err: nil, want: seams.WriteDone},
		"returned a failure": {err: errRefused, want: seams.WriteFailed},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := seams.OutcomeOf(tt.err); got != tt.want {
				t.Errorf("OutcomeOf(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

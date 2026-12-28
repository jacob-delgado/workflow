// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package proc_test

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/proc"
)

// TestAChildIsNotHandedHTTP2HeaderLogging holds the process's GODEBUG as a
// child sees it: gh and glab are Go programs, which under http2debug log
// every header they send, the forge token among them, to the stderr a
// failure carries.
func TestAChildIsNotHandedHTTP2HeaderLogging(t *testing.T) {
	const another = "madvdontneed=1"

	cases := []struct {
		name, godebug, want string
	}{
		{name: "beside another setting", godebug: "http2debug=2," + another, want: another},
		{name: "alone", godebug: "http2debug=1", want: "unset"},
		{name: "not set", godebug: another, want: another},
	}

	for _, setting := range cases {
		t.Run(setting.name, func(t *testing.T) {
			// Arrange
			t.Setenv("GODEBUG", setting.godebug)

			// Act
			output, err := proc.Capture(t.Context(), script(`printf %s "${GODEBUG-unset}"`), nil)

			// Assert
			if got := string(output); err != nil || got != setting.want {
				t.Errorf("under GODEBUG=%s the child saw %q (%v), want %q", setting.godebug, got, err, setting.want)
			}
		})
	}
}

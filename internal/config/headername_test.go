// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/jacob-delgado/workflow/internal/config"
)

func TestAHeaderNameThatIsNoTokenIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"a space":             "X Y",
		"a line break":        "X\nY",
		"a terminal's escape": "\u001b]52;c;x\u0007",
		"a colon":             "X:Y",
		"no name at all":      "",
	}

	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			headers, err := json.Marshal(map[string]string{header: "value"})
			if err != nil {
				t.Fatalf("encoding: %v", err)
			}

			// Act
			_, err = config.Parse(strings.NewReader(`{"jira": {"headers": ` + string(headers) + `}}`))

			// Assert
			if !errors.Is(err, config.ErrInvalid) || !errors.Is(err, config.ErrHeaderName) ||
				!strings.Contains(err.Error(), "jira.headers") || strings.ContainsFunc(err.Error(), unicode.IsControl) {
				t.Errorf("Parse = %v, want ErrHeaderName naming jira.headers, with no control character", err)
			}
		})
	}
}

func TestAHeaderNameThatIsATokenLoads(t *testing.T) {
	t.Parallel()

	// Act
	cfg, err := config.Parse(strings.NewReader(`{"jira": {"headers": {"X-Gateway_Key.1!#$%&'*+^` + "`" +
		`|~": "value"}}}`))

	// Assert
	if err != nil || len(cfg.Jira.Headers) != 1 {
		t.Errorf("Parse = %v, %d headers; want every tchar taken", err, len(cfg.Jira.Headers))
	}
}

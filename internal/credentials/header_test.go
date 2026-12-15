// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// headerHome is a home file sending a gateway header with a value of its own.
const headerHome = `{"jira": {"base_url": "` + jiraURL + `", "headers": {"X-Gateway": "gateway-value-1234"}}}`

func TestApplyUnderTheKeychainIgnoresAHeadersValueInAFile(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, headerHome, `{}`)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{{Where: credentials.WhereHomeFile, What: "jira.headers.X-Gateway"}}
			if err != nil || !reflect.DeepEqual(ignored, want) {
				t.Errorf("Apply = %v, ignoring %+v; want %+v", err, ignored, want)
			}

			value, named := applied.Jira.Headers["X-Gateway"]
			if !named || value != "" || cfg.Jira.Headers["X-Gateway"] == "" {
				t.Errorf("Apply left headers %v (the read's %v); want the name, no value, the read untouched",
					applied.Redacted().Jira.Headers, cfg.Redacted().Jira.Headers)
			}
		})
	}
}

func TestAHeadersValueIsKeptWithSecretSetJiraHeader(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: "jira.headers.X-Gateway"}

	// Act
	said := source.Sentence(config.Files{Home: anasFile}, anasHome)

	// Assert
	if !strings.Contains(said, "`workflow secret set jira-header X-Gateway`") ||
		!strings.HasSuffix(said, "empty its value there, keeping its name.") {
		t.Errorf("Sentence = %q, want it kept with `workflow secret set jira-header X-Gateway`, its value "+
			"emptied", said)
	}
}

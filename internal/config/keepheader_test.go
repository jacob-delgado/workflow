// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// typedHeaderValue is a jira.headers value typed into the editor.
const typedHeaderValue = "typed-header-value-9876"

func TestSettingsKeepsATypedHeaderValueInTheKeychainForItsAddressAndName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		home    string
		wantErr error
		want    []config.TypedSecret
	}{
		"for jira.base_url": {
			home: `{"jira": {"base_url": "` + jiraURL + `", "headers": {"X-Gateway": "file-value", "X-Other": "kept"}}}`,
			want: []config.TypedSecret{
				{Key: config.KeyJiraHeaders, Address: jiraURL, Name: "X-Gateway", Secret: typedHeaderValue},
			},
		},
		"for no address": {home: `{"jira": {"headers": {"X-Gateway": "file-value"}}}`, wantErr: config.ErrNoAddress},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := config.Files{Home: write(t, t.TempDir(), tt.home)}

			read, revision, err := config.LoadLayersAt(files)
			if err != nil {
				t.Fatalf("reading: %v", err)
			}

			edited := read.Redacted()
			edited.Jira.Headers["X-Gateway"] = typedHeaderValue

			var handed []config.TypedSecret

			// Act
			_, _, err = config.SaveEdit(config.Edit{
				Files: files, Read: read, Over: revision, Edited: edited,
				KeepSecrets: func(typed []config.TypedSecret) error {
					handed = typed

					return nil
				},
			})

			// Assert
			saved := reread(t, files)
			if !errors.Is(err, tt.wantErr) || !reflect.DeepEqual(handed, tt.want) ||
				saved.Jira.Headers["X-Gateway"].Reveal() == typedHeaderValue {
				t.Errorf("SaveEdit = %v, handed %+v, the file keeps the typed value %t; want %v, %+v, none in the "+
					"file", err, handed, saved.Jira.Headers["X-Gateway"].Reveal() == typedHeaderValue, tt.wantErr, tt.want)
			}

			if tt.wantErr == nil && (saved.Jira.Headers["X-Other"].Reveal() != "kept" || !hasHeader(saved, "X-Gateway")) {
				t.Errorf("the file holds %+v; want the typed header named, the other kept", saved.Redacted().Jira.Headers)
			}
		})
	}
}

// hasHeader reports cfg names header among jira.headers.
func hasHeader(cfg config.Config, header string) bool {
	_, named := cfg.Jira.Headers[header]

	return named
}

func TestHeldRecordsEachHeaderValueByItsName(t *testing.T) {
	t.Parallel()

	// Arrange
	files := config.Files{Home: write(t, t.TempDir(),
		`{"jira": {"base_url": "`+jiraURL+`", "headers": {"X-Gateway": "value", "X-Empty": ""}}}`)}

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	want := []config.HeldCredential{{Layer: config.LayerHome, Key: "jira.headers.X-Gateway"}}
	if err != nil || !reflect.DeepEqual(cfg.Held, want) {
		t.Errorf("LoadLayersAt = %v, held %+v; want %+v", err, cfg.Held, want)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// typedForgeToken is a forge token typed into the editor.
const typedForgeToken = "typed-forge-token-4321"

func TestSettingsKeepsATypedForgeTokenInTheKeychainForItsHost(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		home    string
		remote  string
		wantErr error
		want    []config.TypedSecret
	}{
		"for forge.host, with no remote": {
			home: `{"forge": {"kind": "github", "host": "git.example.com", "token": "forge-token-file"}}`,
			want: []config.TypedSecret{{Key: config.KeyForgeToken, Address: "git.example.com", Secret: typedForgeToken}},
		},
		"for the remote's host, with no forge.host": {
			home: projectAlone, remote: "github.com",
			want: []config.TypedSecret{{Key: config.KeyForgeToken, Address: "github.com", Secret: typedForgeToken}},
		},
		"for the remote's host over forge.host": {
			home: `{"forge": {"host": "git.example.com"}}`, remote: "gitlab.example.org",
			want: []config.TypedSecret{{Key: config.KeyForgeToken, Address: "gitlab.example.org", Secret: typedForgeToken}},
		},
		"for no host": {home: projectAlone, wantErr: config.ErrNoAddress},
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
			edited.Forge.Token = typedForgeToken

			var handed []config.TypedSecret

			// Act
			_, _, err = config.SaveEdit(config.Edit{
				Files: files, Read: read, Over: revision, Edited: edited, RemoteHost: tt.remote,
				KeepSecrets: func(typed []config.TypedSecret) error {
					handed = typed

					return nil
				},
			})

			// Assert
			written, readErr := os.ReadFile(files.Home)
			if !errors.Is(err, tt.wantErr) || !reflect.DeepEqual(handed, tt.want) || readErr != nil ||
				strings.Contains(string(written), typedForgeToken) {
				t.Errorf("SaveEdit = %v, handed %+v, the file holds the token %t; want %v, %+v, none in the file",
					err, handed, strings.Contains(string(written), typedForgeToken), tt.wantErr, tt.want)
			}
		})
	}
}

func TestATypedForgeTokenWithNoHostIsRefusedNamingForgeHost(t *testing.T) {
	t.Parallel()

	// Arrange
	files := config.Files{Home: write(t, t.TempDir(), projectAlone)}

	read, revision, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}

	edited := read.Redacted()
	edited.Forge.Token = typedForgeToken

	// Act
	_, _, err = config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited,
		KeepSecrets: func([]config.TypedSecret) error { return nil },
	})

	// Assert
	if !errors.Is(err, config.ErrNoAddress) || !strings.Contains(err.Error(), "set forge.host") {
		t.Errorf("SaveEdit = %v, want %v saying to set forge.host", err, config.ErrNoAddress)
	}
}

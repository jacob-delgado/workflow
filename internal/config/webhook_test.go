// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// teamWebhook is the name a keychain keeps the tests' webhook under.
const teamWebhook = "team"

func TestAWebhookNameIsValidated(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		messaging string
		refused   bool
	}{
		"a name":                         {messaging: `{"webhook": "team-releases"}`},
		"a name on Teams":                {messaging: `{"kind": "teams", "webhook": "teams"}`},
		"a name longer than 64":          {messaging: `{"webhook": "` + strings.Repeat("w", 65) + `"}`, refused: true},
		"a name with a control":          {messaging: `{"webhook": "team\u001b]52;c;eA==\u0007"}`, refused: true},
		"a name turned right to left":    {messaging: `{"webhook": "team\u202emaet"}`, refused: true},
		"a name with a zero-width space": {messaging: `{"webhook": "te\u200bam"}`, refused: true},
		"a name beside a user token":     {messaging: `{"client_id": "1.2", "webhook": "team"}`, refused: true},
		"a name with a space is fine":    {messaging: `{"webhook": "team releases"}`},
		"no name and no webhook at all":  {messaging: `{}`},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			write(t, dir, `{"messaging": `+tt.messaging+`}`)

			// Act
			_, err := config.Load(dir, t.TempDir())

			// Assert
			refused := errors.Is(err, config.ErrInvalid) && strings.Contains(err.Error(), config.KeyWebhook)
			if refused != tt.refused || (!tt.refused && err != nil) {
				t.Errorf("Load = %v; refused naming messaging.webhook %t, want %t", err, refused, tt.refused)
			}
		})
	}
}

func TestAWebhookNameThatIsNoTextIsRefused(t *testing.T) {
	t.Parallel()

	// Act
	err := config.CheckWebhookName("team\xff")

	// Assert
	if !errors.Is(err, config.ErrInvalidWebhookName) {
		t.Errorf("CheckWebhookName = %v, want %v", err, config.ErrInvalidWebhookName)
	}
}

func TestAWebhookIsMissingUnderEachStore(t *testing.T) {
	t.Parallel()

	named := config.Messaging{Webhook: teamWebhook}
	addressed := config.Messaging{WebhookURL: webhookURL}
	cases := map[string]struct {
		messaging config.Messaging
		store     config.CredentialStore
		want      []string
	}{
		"named, under the keychain": {messaging: named, store: config.CredentialStoreMacOSKeychain},
		"addressed, under the keychain": {
			messaging: addressed, store: config.CredentialStoreSecretService, want: []string{config.KeyWebhook},
		},
		"addressed, under the files": {messaging: addressed, store: config.CredentialStoreFiles},
		"named, under the files": {
			messaging: named, store: config.CredentialStoreFiles, want: []string{config.KeyWebhookURL},
		},
		"none on Teams, under the keychain": {
			messaging: config.Messaging{Kind: config.KindTeams}, store: config.CredentialStoreMacOSKeychain,
			want: []string{config.KeyWebhook},
		},
		"none on Slack, under the keychain": {
			messaging: config.Messaging{}, store: config.CredentialStoreMacOSKeychain,
			want: []string{"messaging.client_id (workflow slack login) or messaging.webhook"},
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			missing := config.Config{Messaging: tt.messaging}.Missing(tt.store)

			// Assert
			if !reflect.DeepEqual(missing, tt.want) {
				t.Errorf("Missing = %q, want %q", missing, tt.want)
			}
		})
	}
}

func TestATypedWebhookIsKeptForItsName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		home    string
		wantErr error
		want    []config.TypedSecret
	}{
		"for messaging.webhook": {
			home: `{"messaging": {"webhook": "team"}}`,
			want: []config.TypedSecret{{Key: config.KeyWebhookURL, Address: teamWebhook, Secret: webhookURL}},
		},
		"for no name": {home: `{"messaging": {"channel": "#dev"}}`, wantErr: config.ErrNoAddress},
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
			edited.Messaging.WebhookURL = webhookURL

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
			if saved := reread(t, files); !errors.Is(err, tt.wantErr) || !reflect.DeepEqual(handed, tt.want) ||
				saved.Messaging.WebhookURL != "" {
				t.Errorf("SaveEdit = %v, handed %+v, the file holds the URL %t; want %v, %+v, none in the file",
					err, handed, saved.Messaging.WebhookURL != "", tt.wantErr, tt.want)
			}
		})
	}
}

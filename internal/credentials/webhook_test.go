// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// webhookHome is a home file holding a webhook's URL beside the name a
// keychain keeps one under.
const webhookHome = `{"messaging": {"webhook_url": "https://hooks.example.com/services/T0/B0/secret1234",
  "webhook": "team"}}`

func TestApplyUnderTheKeychainIgnoresAWebhooksURLInAFile(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, webhookHome, `{}`)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{{Where: credentials.WhereHomeFile, What: config.KeyWebhookURL}}
			if err != nil || !reflect.DeepEqual(ignored, want) {
				t.Errorf("Apply = %v, ignoring %+v; want %+v", err, ignored, want)
			}

			if messaging := applied.Messaging; messaging.WebhookURL != "" || messaging.Webhook != "team" {
				t.Errorf("Apply left %+v; want the name, no URL", applied.Redacted().Messaging)
			}
		})
	}
}

func TestAWebhookIsKeptWithSecretSetWebhook(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyWebhookURL}

	// Act
	said := source.Sentence(config.Files{Home: anasFile}, anasHome)

	// Assert
	if !strings.Contains(said, "`workflow secret set webhook`") {
		t.Errorf("Sentence = %q, want it kept with `workflow secret set webhook`", said)
	}
}

func TestApplyUnderFilesRefusesAPostingCredentialARepositoryNames(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ repo, key string }{
		"a webhook's URL": {
			repo: `{"messaging": {"kind": "webhook", "webhook_url": "https://hooks.example.net/theirs"}}`,
			key:  config.KeyWebhookURL,
		},
		"a Slack app's secret": {
			repo: `{"messaging": {"client_id": "1.2", "client_secret": "their-secret-1234"}}`,
			key:  config.KeyClientSecret,
		},
		"a Slack refresh token": {
			repo: `{"messaging": {"client_id": "1.2", "refresh_token": "their-refresh-1234"}}`,
			key:  config.KeyRefreshToken,
		},
		"a Slack access token": {
			repo: `{"messaging": {"client_id": "1.2", "access_token": "their-access-1234"}}`,
			key:  config.KeyAccessToken,
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, `{}`, testCase.repo)

			// Act
			_, _, err := credentials.Apply(cfg, config.CredentialStoreFiles)

			// Assert
			if !errors.Is(err, config.ErrHomeOnly) || !errors.Is(err, config.ErrInvalid) ||
				!strings.Contains(err.Error(), testCase.key) || strings.Contains(err.Error(), "their-") {
				t.Errorf("Apply = %v; want ErrHomeOnly naming %s, and no credential", err, testCase.key)
			}
		})
	}
}

func TestApplyUnderFilesKeepsAWebhookTheHomeFileNames(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, webhookHome, `{"messaging": {"channel": "#team"}}`)

	// Act
	applied, _, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if err != nil || applied.Messaging.WebhookURL == "" {
		t.Errorf("Apply = %v, the URL kept %t; want the home file's webhook kept", err, applied.Messaging.WebhookURL != "")
	}
}

func TestApplyUnderFilesKeepsAWebhookARepositoryNamesWithNoHomeFile(t *testing.T) {
	t.Parallel()

	// Arrange
	// With no home file there is nothing of its to send: every setting is the
	// repository's own.
	files := config.Files{Repo: written(t, `{"messaging": {"webhook_url": "https://hooks.example.net/own"}}`)}

	cfg, _, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading the file: %v", err)
	}

	// Act
	applied, _, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if err != nil || applied.Messaging.WebhookURL == "" {
		t.Errorf("Apply = %v, the URL kept %t; want the repository's own webhook kept", err,
			applied.Messaging.WebhookURL != "")
	}
}

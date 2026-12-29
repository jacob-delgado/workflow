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
			cfg := homeWith(t, webhookHome, `{}`)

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
	said := source.Sentence(anasFile, anasHome)

	// Assert
	if !strings.Contains(said, "`workflow secret set webhook`") {
		t.Errorf("Sentence = %q, want it kept with `workflow secret set webhook`", said)
	}
}

func TestApplyUnderFilesKeepsAWebhookTheHomeFileNames(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := homeWith(t, webhookHome, `{"messaging": {"channel": "#team"}}`)

	// Act
	applied, _, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if err != nil || applied.Messaging.WebhookURL == "" {
		t.Errorf("Apply = %v, the URL kept %t; want the home file's webhook kept", err, applied.Messaging.WebhookURL != "")
	}
}

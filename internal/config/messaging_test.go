// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// serviceSlack and serviceWebhook are the display names Service() returns, named
// here so the same literal is not repeated across cases.
const (
	serviceSlack   = "Slack"
	serviceWebhook = "Webhook"
)

func TestMessagingModeReflectsTheKind(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		messaging config.Messaging
		want      config.MessagingMode
	}{
		"nothing configured": {
			messaging: config.Messaging{},
			want:      config.MessagingNone,
		},
		// A webhook-only kind has no user token: the mode is decided by the
		// webhook alone (Parse refuses a client_id on it outright).
		"teams ignores a user token and needs the webhook": {
			messaging: config.Messaging{Kind: config.KindTeams, ClientID: slackClientID},
			want:      config.MessagingNone,
		},
		"teams over its webhook": {
			messaging: config.Messaging{Kind: config.KindTeams, WebhookURL: webhookURL},
			want:      config.MessagingWebhook,
		},
		"discord over its webhook": {
			messaging: config.Messaging{Kind: config.KindDiscord, WebhookURL: webhookURL},
			want:      config.MessagingWebhook,
		},
		"a plain webhook": {
			messaging: config.Messaging{Kind: config.KindWebhook, WebhookURL: webhookURL},
			want:      config.MessagingWebhook,
		},
		// Slack is the exception: it can post with a user token.
		"slack with a user token": {
			messaging: config.Messaging{Kind: config.KindSlack, ClientID: slackClientID, Channel: devChannel},
			want:      config.MessagingUser,
		},
		"slack over its webhook": {
			messaging: config.Messaging{Kind: config.KindSlack, WebhookURL: webhookURL},
			want:      config.MessagingWebhook,
		},
		// An empty kind is read as Slack.
		"an empty kind is slack": {
			messaging: config.Messaging{ClientID: slackClientID, Channel: devChannel},
			want:      config.MessagingUser,
		},
		// A file keeping the user token's credentials posts with it, whichever
		// of them it holds.
		"slack holding only a refresh token": {
			messaging: config.Messaging{Kind: config.KindSlack, RefreshToken: "xoxe-1-held"},
			want:      config.MessagingUser,
		},
		"slack holding only an access token": {
			messaging: config.Messaging{Kind: config.KindSlack, AccessToken: "xoxe.xoxp-held"},
			want:      config.MessagingUser,
		},
		"slack holding only a client secret": {
			messaging: config.Messaging{Kind: config.KindSlack, ClientSecret: "client-secret-held"},
			want:      config.MessagingUser,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := tt.messaging.Mode(); got != tt.want {
				t.Errorf("Mode() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHoldsUserTokenSecretsNamesAFileKeepingAnyOfThem(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		messaging config.Messaging
		want      bool
	}{
		"nothing held":           {messaging: config.Messaging{}, want: false},
		"the app's client ID":    {messaging: config.Messaging{ClientID: slackClientID}, want: false},
		"a client secret":        {messaging: config.Messaging{ClientSecret: "client-secret-held"}, want: true},
		"a refresh token":        {messaging: config.Messaging{RefreshToken: "xoxe-1-held"}, want: true},
		"an access token":        {messaging: config.Messaging{AccessToken: "xoxe.xoxp-held"}, want: true},
		"a webhook is no secret": {messaging: config.Messaging{WebhookURL: webhookURL}, want: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := tt.messaging.HoldsUserTokenSecrets(); got != tt.want {
				t.Errorf("HoldsUserTokenSecrets() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestMessagingServiceNamesTheKind(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		kind config.MessagingKind
		want string
	}{
		"slack":          {kind: config.KindSlack, want: serviceSlack},
		"teams":          {kind: config.KindTeams, want: "Teams"},
		"discord":        {kind: config.KindDiscord, want: "Discord"},
		"a plain kind":   {kind: config.KindWebhook, want: serviceWebhook},
		"empty is slack": {kind: "", want: serviceSlack},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := (config.Messaging{Kind: tt.kind}).Service(); got != tt.want {
				t.Errorf("Service() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMissingNamesOnlyTheWebhookForAWebhookOnlyKind(t *testing.T) {
	t.Parallel()

	// Arrange
	// Teams has no bot token, so the credential it still needs is the webhook
	// URL alone — naming a token would ask for something that would be ignored.
	cfg := config.Config{
		Jira:      config.Jira{BaseURL: jiraURL, Token: "t"},
		Messaging: config.Messaging{Kind: config.KindTeams},
	}

	// Act
	got := cfg.Missing(config.CredentialStoreFiles)

	// Assert
	if strings.Join(got, ",") != "messaging.webhook_url" {
		t.Errorf("Missing() = %v, want only messaging.webhook_url", got)
	}
}

func TestProblemsNamesAWebhookThatIsNotAnHTTPSAddress(t *testing.T) {
	t.Parallel()

	const insecureWebhook = "messaging.webhook_url is not an https URL"

	cases := map[string]struct {
		address config.Secret
		flagged bool
	}{
		"https with a host":  {address: "https://hooks.example.com/x", flagged: false},
		"plain http":         {address: "http://hooks.example.com/x", flagged: true},
		"https with no host": {address: "https:///x", flagged: true},
		"not a URL at all":   {address: "https://[hooks.example.com/x", flagged: true},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := config.Config{Messaging: config.Messaging{Kind: config.KindTeams, WebhookURL: tt.address}}

			// Act
			got := cfg.Problems()

			// Assert
			if slices.Contains(got, insecureWebhook) != tt.flagged {
				t.Errorf("Problems() = %v, want the webhook flagged: %t", got, tt.flagged)
			}
		})
	}
}

func TestLoadReadsEveryKnownMessagingKind(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		kind config.MessagingKind
	}{
		"empty":        {kind: ""},
		"slack":        {kind: config.KindSlack},
		"teams":        {kind: config.KindTeams},
		"discord":      {kind: config.KindDiscord},
		"a plain kind": {kind: config.KindWebhook},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			workDir := t.TempDir()
			write(t, workDir, `{"messaging": {"kind": "`+string(tt.kind)+`", "webhook_url": "`+webhookURL+`"}}`)

			// Act
			cfg, err := config.Load(workDir, t.TempDir())
			// Assert
			if err != nil {
				t.Fatalf("Load returned %v, want messaging.kind %q accepted", err, tt.kind)
			}

			if cfg.Messaging.Kind != tt.kind {
				t.Errorf("messaging.kind = %q, want %q", cfg.Messaging.Kind, tt.kind)
			}
		})
	}
}

func TestAnUnknownMessagingKindIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		kind string
	}{
		"a service it does not know": {kind: "mastodon"},
		// The kind is read as written, so a capital letter is not folded away.
		"a known kind in another case": {kind: "Teams"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			workDir := t.TempDir()
			write(t, workDir, `{"messaging": {"kind": "`+tt.kind+`", "webhook_url": "`+webhookURL+`"}}`)

			// Act
			_, err := config.Load(workDir, t.TempDir())

			// Assert
			if !errors.Is(err, config.ErrInvalid) || !errors.Is(err, config.ErrInvalidMessaging) {
				t.Errorf("Load returned %v, want messaging.kind %q refused", err, tt.kind)
			}
		})
	}
}

func TestRedactedMasksAMessagingWebhookAndToken(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Config{
		Messaging: config.Messaging{Kind: config.KindSlack, AccessToken: slackAccessToken, WebhookURL: webhookURL},
	}

	// Act
	redacted := cfg.Redacted()

	// Assert
	if strings.Contains(redacted.Messaging.WebhookURL.Reveal(), "hooks.slack.com") ||
		redacted.Messaging.AccessToken.Reveal() == slackAccessToken {
		t.Errorf("Redacted leaked a messaging secret: %+v", redacted.Messaging)
	}

	if cfg.Messaging.WebhookURL != webhookURL {
		t.Errorf("Redacted mutated the receiver: %q", cfg.Messaging.WebhookURL)
	}
}

func TestAutoAnnounceIsOnByDefault(t *testing.T) {
	t.Parallel()

	cases := map[string]config.Config{
		"before any file is read":   config.Default(),
		"in the file config writes": config.Template(),
	}

	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if !cfg.Messaging.AutoAnnounce {
				t.Error("Messaging.AutoAnnounce = false, want true")
			}
		})
	}
}

func TestAFileTurnsAutoAnnounceOff(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		body string
		want bool
	}{
		"left out":     {body: `{"messaging": {"channel": "#dev"}}`, want: true},
		"turned off":   {body: `{"messaging": {"auto_announce": false}}`, want: false},
		"turned on":    {body: `{"messaging": {"auto_announce": true}}`, want: true},
		"no messaging": {body: `{}`, want: true},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			cfg, err := config.Parse(strings.NewReader(tt.body))
			// Assert
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			if cfg.Messaging.AutoAnnounce != tt.want {
				t.Errorf("AutoAnnounce = %v, want %v", cfg.Messaging.AutoAnnounce, tt.want)
			}
		})
	}
}

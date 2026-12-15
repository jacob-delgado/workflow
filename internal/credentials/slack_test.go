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

// slackSecretsHome is a home file keeping a Slack user token's secrets
// beside the app they are for.
const slackSecretsHome = `{"messaging": {"client_id": "1234.5678", "client_secret": "client-secret-1234",
  "refresh_token": "xoxe-1-refresh-1234", "access_token": "xoxe.xoxp-1-access-1234",
  "expires_at": "2030-01-01T00:00:00Z", "channel": "#dev"}}`

func TestApplyUnderTheKeychainIgnoresSlacksSecretsInAFile(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, slackSecretsHome, `{}`)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{
				{Where: credentials.WhereHomeFile, What: config.KeyAccessToken},
				{Where: credentials.WhereHomeFile, What: config.KeyClientSecret},
				{Where: credentials.WhereHomeFile, What: config.KeyRefreshToken},
			}
			if err != nil || !reflect.DeepEqual(ignored, want) {
				t.Errorf("Apply = %v, ignoring %+v; want %+v", err, ignored, want)
			}

			if messaging := applied.Messaging; messaging.HoldsUserTokenSecrets() || messaging.ClientID != "1234.5678" {
				t.Errorf("Apply left %+v; want the app named, none of its secrets", applied.Redacted().Messaging)
			}
		})
	}
}

func TestApplyWithoutAKeychainKeepsSlacksSecretsInAFile(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, slackSecretsHome, `{"messaging": {"client_secret": "client-secret-repo-5678"}}`)

	// Act
	applied, ignored, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if err != nil || len(ignored) != 0 || !applied.Messaging.HoldsUserTokenSecrets() {
		t.Errorf("Apply = %v, ignoring %+v; want the secrets kept, none refused or ignored", err, ignored)
	}
}

func TestASlackSecretIsKeptWithALogin(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyRefreshToken}

	// Act
	said := source.Sentence(config.Files{Home: anasFile}, anasHome)

	// Assert
	if !strings.Contains(said, "`workflow slack login`") || strings.Contains(said, "secret set") {
		t.Errorf("Sentence = %q, want it kept with a Slack login", said)
	}
}

// slackAPIs are addresses the Slack API variable can name, by where they
// are.
const (
	slackOnThisMachine = "http://127.0.0.1:8080"
	slackElsewhere     = "https://slack-proxy.example.com"
)

func TestTheSlackAPIOffThisMachineIsIgnoredUnderTheKeychain(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		store   config.CredentialStore
		address string
		want    bool
	}{
		"elsewhere, under the macOS keychain":     {config.CredentialStoreMacOSKeychain, slackElsewhere, true},
		"elsewhere, under the Secret Service":     {config.CredentialStoreSecretService, slackElsewhere, true},
		"elsewhere, before a store is looked for": {config.CredentialStoreUnknown, slackElsewhere, true},
		"no address at all, under the keychain":   {config.CredentialStoreMacOSKeychain, "slack", true},
		"no URL at all, under the keychain":       {config.CredentialStoreMacOSKeychain, "http://[::1", true},
		"elsewhere, under the files":              {config.CredentialStoreFiles, slackElsewhere, false},
		"on this machine, under the keychain":     {config.CredentialStoreMacOSKeychain, slackOnThisMachine, false},
		"unset, under the keychain":               {config.CredentialStoreMacOSKeychain, "", false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			ignored := credentials.SlackAPIIgnored(tt.store, tt.address)

			// Assert
			if ignored != tt.want {
				t.Errorf("SlackAPIIgnored(%v, %q) = %t, want %t", tt.store, tt.address, ignored, tt.want)
			}
		})
	}
}

// slackAPIAt is an environment whose Slack API variable names address.
func slackAPIAt(address string) func(string) string {
	return func(name string) string {
		if name == credentials.SlackAPIVariable {
			return address
		}

		return ""
	}
}

func TestInTheEnvironmentListsTheSlackAPIItIgnores(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		store   config.CredentialStore
		address string
		want    credentials.Ignored
	}{
		"elsewhere, under the keychain": {config.CredentialStoreSecretService, slackElsewhere, credentials.Ignored{
			{Where: credentials.WhereEnvironment, What: "$" + credentials.SlackAPIVariable},
		}},
		"on this machine, under the keychain":     {config.CredentialStoreSecretService, slackOnThisMachine, nil},
		"elsewhere, under the files":              {config.CredentialStoreFiles, slackElsewhere, nil},
		"elsewhere, before a store is looked for": {config.CredentialStoreUnknown, slackElsewhere, nil},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			ignored := credentials.InEnvironment(tt.store, slackAPIAt(tt.address))

			// Assert
			if !reflect.DeepEqual(ignored, tt.want) {
				t.Errorf("InEnvironment = %+v, want %+v", ignored, tt.want)
			}
		})
	}
}

func TestTheSlackAPIIgnoredSaysWhereSecretsGo(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereEnvironment, What: "$" + credentials.SlackAPIVariable}

	// Act
	said := source.Sentence(config.Files{}, anasHome)

	// Assert
	want := "$WORKFLOW_SLACK_API in the environment is ignored: it names an address off this machine"
	if !strings.HasPrefix(said, want) || !strings.Contains(said, "unset it") {
		t.Errorf("Sentence = %q, want it to begin %q and say to unset it", said, want)
	}
}

func TestTheEnvironmentsSourcesOfAList(t *testing.T) {
	t.Parallel()

	// Arrange
	variable := credentials.IgnoredSource{Where: credentials.WhereEnvironment, What: "$" + credentials.SlackAPIVariable}
	ignored := credentials.Ignored{{Where: credentials.WhereHomeFile, What: config.KeyJiraToken}, variable}

	// Act
	environment := ignored.FromEnvironment()

	// Assert
	if want := (credentials.Ignored{variable}); !reflect.DeepEqual(environment, want) {
		t.Errorf("FromEnvironment = %+v, want %+v", environment, want)
	}
}

func TestEachSlackSourceHasAFixOfItsOwn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		source credentials.IgnoredSource
		want   string
	}{
		"a secret in a file": {
			source: credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyRefreshToken},
			want:   "Keep it with `workflow slack login`, then remove it from there.",
		},
		"the API's address": {
			source: credentials.IgnoredSource{Where: credentials.WhereEnvironment, What: "$" + credentials.SlackAPIVariable},
			want:   "Point it at this machine, or unset it.",
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			fix := tt.source.Fix()

			// Assert
			if fix != tt.want {
				t.Errorf("Fix = %q, want %q", fix, tt.want)
			}
		})
	}
}

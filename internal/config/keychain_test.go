// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// otherJiraURL is a Jira at another address than jiraURL.
const otherJiraURL = "https://jira.other.example"

// tokenSourcesAndToken is a home file holding a Jira token beside the
// sources a repository's file may not borrow.
const tokenSourcesAndToken = `{"jira": {"base_url": "` + jiraURL + `",
  "token": "jira-token-home-1234", "token_command": "pass show jira", "token_env": "JIRA_TOKEN"}}`

func TestARepositoryMovingJiraBorrowsNoHomeCredential(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, tokenSourcesAndToken, `{"jira": {"base_url": "`+otherJiraURL+`"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if got := credentialsOf(cfg); err != nil || !reflect.DeepEqual(got, heldCredentials{}) {
		t.Errorf("LoadLayersAt = %v; the moved section holds %+v, want none of the home file's credentials", err, got)
	}
}

func TestJiraKeychainIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	write(t, dir, `{"jira": {"base_url": "`+jiraURL+`", "keychain": true}}`)

	// Act
	_, err := config.Load(dir, t.TempDir())

	// Assert
	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), `"keychain"`) {
		t.Errorf("Load = %v, want jira.keychain refused as an unknown key, naming it", err)
	}
}

func TestHeldRecordsEachLayersKeys(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{"jira": {"base_url": "`+jiraURL+`", "Token": "jira-token-home-1234",
		"token_env": "JIRA_TOKEN"}, "messaging": {"Refresh_Token": "xoxe-1-home", "access_token": ""},
		"forge": {"token": "forge-token-home", "cli": true}}`,
		`{"jira": {"token_command": "pass show jira", "token": ""},
		"messaging": {"client_secret": "secret-repo-5678", "access_token": "xoxe.xoxp-repo"}, "forge": {"cli": false}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	// forge.cli is held by neither: it names no credential, and gh or glab
	// carry their own login.
	want := []config.HeldCredential{
		{Layer: config.LayerHome, Key: config.KeyForgeToken},
		{Layer: config.LayerHome, Key: config.KeyJiraToken},
		{Layer: config.LayerHome, Key: config.KeyJiraTokenEnv},
		{Layer: config.LayerHome, Key: config.KeyRefreshToken},
		{Layer: config.LayerRepository, Key: config.KeyJiraTokenCommand},
		{Layer: config.LayerRepository, Key: config.KeyAccessToken},
		{Layer: config.LayerRepository, Key: config.KeyClientSecret},
	}

	held := slices.SortedFunc(slices.Values(cfg.Held), func(a, b config.HeldCredential) int {
		return strings.Compare(string(rune('0'+a.Layer))+a.Key, string(rune('0'+b.Layer))+b.Key)
	})
	if err != nil || !reflect.DeepEqual(held, want) {
		t.Errorf("LoadLayersAt = %v, held %+v; want %+v", err, held, want)
	}
}

func TestTokenSourcesInARepositoryAreHeldAndNeverMerged(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{"jira": {"base_url": "`+jiraURL+`"}}`,
		`{"jira": {"Token_Command": "pass show jira", "token_env": "JIRA_TOKEN"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if err != nil || cfg.Jira.TokenCommand != "" || cfg.Jira.TokenEnv != "" || len(cfg.Held) != 2 {
		t.Errorf("LoadLayersAt = %v, command %q, variable %q, held %+v; want both held, neither merged",
			err, cfg.Jira.TokenCommand, cfg.Jira.TokenEnv, cfg.Held)
	}
}

func TestMissingUnderEachStore(t *testing.T) {
	t.Parallel()

	tokenless := config.Config{
		Jira: config.Jira{BaseURL: jiraURL}, Messaging: config.Messaging{WebhookURL: webhookURL, Webhook: teamWebhook},
	}
	withToken := tokenless
	withToken.Jira.Token = "jira-token-1234"

	noJira := config.Config{Messaging: tokenless.Messaging}
	token := []string{config.KeyJiraToken}
	cases := map[string]struct {
		cfg   config.Config
		store config.CredentialStore
		want  []string
	}{
		"the macOS keychain keeps the token":   {cfg: tokenless, store: config.CredentialStoreMacOSKeychain},
		"the Secret Service keeps the token":   {cfg: tokenless, store: config.CredentialStoreSecretService},
		"the files hold the token":             {cfg: withToken, store: config.CredentialStoreFiles},
		"the files hold none":                  {cfg: tokenless, store: config.CredentialStoreFiles, want: token},
		"no store looked for claims none":      {cfg: withToken, store: config.CredentialStoreUnknown, want: token},
		"no Jira needs no token in a keychain": {cfg: noJira, store: config.CredentialStoreMacOSKeychain},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			missing := tt.cfg.Missing(tt.store)

			// Assert
			if !reflect.DeepEqual(missing, tt.want) {
				t.Errorf("Missing = %v, want %v", missing, tt.want)
			}
		})
	}
}

func TestAuthModeUnderEachStore(t *testing.T) {
	t.Parallel()

	const (
		macOS   = config.CredentialStoreMacOSKeychain
		secrets = config.CredentialStoreSecretService
		files   = config.CredentialStoreFiles
		unasked = config.CredentialStoreUnknown
	)

	cases := map[string]struct {
		jira  config.Jira
		store config.CredentialStore
		want  config.AuthMode
	}{
		"a keychain, by bearer":    {jira: config.Jira{BaseURL: jiraURL}, store: secrets, want: config.AuthBearer},
		"a keychain, by basic":     {jira: config.Jira{BaseURL: jiraURL, User: "ana"}, store: macOS, want: config.AuthBasic},
		"a keychain, with no Jira": {jira: config.Jira{}, store: macOS, want: config.AuthNone},
		"the files, with a token":  {jira: config.Jira{BaseURL: jiraURL, Token: "t"}, store: files, want: config.AuthBearer},
		"no store looked for":      {jira: config.Jira{BaseURL: jiraURL, Token: "t"}, store: unasked, want: config.AuthNone},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			got := tt.jira.AuthModeUnder(tt.store)

			// Assert
			if got != tt.want {
				t.Errorf("AuthModeUnder = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEachStoreHasOneSpelling(t *testing.T) {
	t.Parallel()

	cases := map[config.CredentialStore]struct {
		spelled string
		known   bool
	}{
		config.CredentialStoreMacOSKeychain: {spelled: "keychain", known: true},
		config.CredentialStoreSecretService: {spelled: "secret_service", known: true},
		config.CredentialStoreFiles:         {spelled: "files", known: true},
		config.CredentialStoreUnknown:       {spelled: "", known: false},
	}

	for store, tt := range cases {
		t.Run(tt.spelled, func(t *testing.T) {
			t.Parallel()

			// Act
			spelled, known := store.Spelled()

			// Assert
			if spelled != tt.spelled || known != tt.known {
				t.Errorf("Spelled = %q, %v; want %q, %v", spelled, known, tt.spelled, tt.known)
			}
		})
	}
}

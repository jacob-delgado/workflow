// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

// Confluence is optional, read only, and reached with a token of its own,
// sent to confluence.base_url alone: its address is checked as Jira's is,
// and refused in its own key's words; its token is masked wherever the
// configuration is shown and kept as Jira's is.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// The Confluence address and token the tests below use.
const (
	confluenceURL   = "https://wiki.example.com/confluence"
	confluenceToken = "confluence-test-token-not-real"
)

// confluenceHome is a home file reaching Jira and Confluence, each with a
// token of its own in the file.
const confluenceHome = `{
  "jira": {"base_url": "https://jira.example.com", "token": "jira-token-home-1234"},
  "confluence": {"base_url": "` + confluenceURL + `", "token": "` + confluenceToken + `"}
}`

func TestAConfluenceBaseURLIsRefusedInItsOwnKeysWords(t *testing.T) {
	t.Parallel()

	const loggedIn = "https://" + loginUser + ":" + loginPassword + "@wiki.example.com"

	cases := map[string]struct {
		raw  string
		want error
	}{
		"an https address":      {raw: confluenceURL, want: nil},
		"http to here":          {raw: "http://127.0.0.1:8090", want: nil},
		"http to another host":  {raw: "http://wiki.example.com", want: config.ErrInvalidConfluenceURL},
		"an address, no scheme": {raw: "wiki.example.com", want: config.ErrInvalidConfluenceURL},
		"a login":               {raw: loggedIn, want: config.ErrCredentialInConfluenceURL},
		"a query":               {raw: confluenceURL + "?space=DOCS", want: config.ErrInvalidConfluenceURL},
		"an empty query":        {raw: confluenceURL + "?", want: config.ErrInvalidConfluenceURL},
		"a fragment":            {raw: confluenceURL + "#top", want: config.ErrInvalidConfluenceURL},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(`{"confluence": {"base_url": "` + tt.raw + `"}}`))

			// Assert
			if !errors.Is(err, tt.want) {
				t.Fatalf("Parse of %q = %v, want %v", tt.raw, err, tt.want)
			}

			if err != nil && (strings.Contains(err.Error(), "jira") || strings.Contains(err.Error(), loginPassword) ||
				!strings.Contains(err.Error(), "confluence.base_url")) {
				t.Errorf("Parse of %q = %q, want a refusal naming confluence.base_url alone, quoting nothing", tt.raw, err)
			}
		})
	}
}

func TestAJiraBaseURLWithAQueryIsStillAccepted(t *testing.T) {
	t.Parallel()

	// Act
	err := config.CheckBaseURL(jiraURL + "/?x=1")
	// Assert
	if err != nil {
		t.Errorf("CheckBaseURL = %v, want Jira's address held to the checks it always was", err)
	}
}

func TestRedactedMasksTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Config{Confluence: config.Confluence{BaseURL: confluenceURL, Token: confluenceToken}}

	// Act
	redacted := cfg.Redacted()

	// Assert
	if strings.Contains(redacted.Confluence.Token.Reveal(), "test-token") || redacted.Confluence.Token == "" {
		t.Errorf("Redacted Confluence token = %q, want it masked", redacted.Confluence.Token.Reveal())
	}
}

func TestRedactedMasksALoginInTheConfluenceBaseURL(t *testing.T) {
	t.Parallel()

	// Arrange
	loggedIn := "https://" + loginUser + ":" + loginPassword + "@wiki.example.com"
	cfg := config.Config{Confluence: config.Confluence{BaseURL: loggedIn}}

	// Act
	redacted := cfg.Redacted()

	// Assert
	if strings.Contains(redacted.Confluence.BaseURL, loginPassword) {
		t.Errorf("Redacted confluence.base_url = %q, want its login masked", redacted.Confluence.BaseURL)
	}
}

func TestRedactTextMasksTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Config{Confluence: config.Confluence{BaseURL: confluenceURL, Token: confluenceToken}}

	// Act
	text := cfg.RedactText("the server said: bad token " + confluenceToken)

	// Assert
	if strings.Contains(text, confluenceToken) {
		t.Errorf("RedactText = %q, want the Confluence token masked", text)
	}
}

func TestAMaskedConfluenceTokenKeepsTheStoredOne(t *testing.T) {
	t.Parallel()

	// Arrange
	stored := config.Config{Confluence: config.Confluence{BaseURL: confluenceURL, Token: confluenceToken}}
	incoming := stored.Redacted()

	// Act
	kept := config.KeepStored(incoming, stored, nil)

	// Assert
	if kept.Confluence.Token != confluenceToken {
		t.Errorf("KeepStored Confluence token = %q, want the stored one kept", kept.Confluence.Token)
	}
}

func TestRemovingTheConfluenceTokenEmptiesIt(t *testing.T) {
	t.Parallel()

	// Arrange
	stored := config.Config{Confluence: config.Confluence{BaseURL: confluenceURL, Token: confluenceToken}}

	// Act
	kept := config.KeepStored(stored.Redacted(), stored, []config.Credential{config.CredentialConfluenceToken})

	// Assert
	if kept.Confluence.Token != "" {
		t.Errorf("KeepStored Confluence token = %q, want it removed", kept.Confluence.Token)
	}
}

func TestAConfluenceWithNoTokenIsMissingOneWhereTheFilesKeepCredentials(t *testing.T) {
	t.Parallel()

	const files, keychain = config.CredentialStoreFiles, config.CredentialStoreSecretService

	bare := config.Confluence{BaseURL: confluenceURL}
	with := func(change func(*config.Confluence)) config.Confluence {
		changed := bare
		change(&changed)

		return changed
	}

	cases := map[string]struct {
		store config.CredentialStore
		cfg   config.Confluence
		want  bool
	}{
		"no token, the files":      {store: files, cfg: bare, want: true},
		"a variable, the files":    {store: files, cfg: with(func(c *config.Confluence) { c.TokenEnv = "WIKI" })},
		"a command, the files":     {store: files, cfg: with(func(c *config.Confluence) { c.TokenCommand = "pass" })},
		"a token, the files":       {store: files, cfg: with(func(c *config.Confluence) { c.Token = confluenceToken })},
		"no token, a keychain":     {store: keychain, cfg: bare, want: false},
		"no Confluence, the files": {store: files, cfg: config.Confluence{}, want: false},
		"no store looked for":      {store: config.CredentialStoreUnknown, cfg: bare, want: true},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := config.Config{Confluence: tt.cfg}

			// Act
			missing := cfg.Missing(tt.store)

			// Assert
			if got := containsKey(missing, config.KeyConfluenceToken); got != tt.want {
				t.Errorf("Missing = %v, naming confluence.token %t, want %t", missing, got, tt.want)
			}
		})
	}
}

func TestTheConfluenceTokenAuthenticatesAsBearerAlone(t *testing.T) {
	t.Parallel()

	addressed := config.Confluence{BaseURL: confluenceURL}
	tokened := config.Confluence{BaseURL: confluenceURL, Token: confluenceToken}

	const macOS = config.CredentialStoreMacOSKeychain

	cases := map[string]struct {
		store config.CredentialStore
		cfg   config.Confluence
		want  config.AuthMode
	}{
		"a keychain, an address":  {store: macOS, cfg: addressed, want: config.AuthBearer},
		"a keychain, no address":  {store: macOS, cfg: config.Confluence{}, want: config.AuthNone},
		"secret service, address": {store: config.CredentialStoreSecretService, cfg: addressed, want: config.AuthBearer},
		"the files, a token":      {store: config.CredentialStoreFiles, cfg: tokened, want: config.AuthBearer},
		"the files, no token":     {store: config.CredentialStoreFiles, cfg: addressed, want: config.AuthNone},
		"no store, a token":       {store: config.CredentialStoreUnknown, cfg: tokened, want: config.AuthNone},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := tt.cfg.AuthModeUnder(tt.store); got != tt.want {
				t.Errorf("AuthModeUnder = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAConfluenceTokenTypedWithNoAddressIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readHome(t)
	edited := read.Redacted()
	edited.Confluence.Token = typedToken
	kept := keptTokens{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	if !errors.Is(err, config.ErrNoAddress) || !strings.Contains(err.Error(), "confluence.base_url") || len(kept) != 0 {
		t.Errorf("SaveEdit = %v, kept %d; want ErrNoAddress naming confluence.base_url and nothing kept", err, len(kept))
	}
}

func TestAConfluenceTokenTypedUnderAKeychainIsHandedToItsItem(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readHome(t)
	edited := read.Redacted()
	edited.Confluence.BaseURL, edited.Confluence.Token = confluenceURL, typedToken

	var handed []config.TypedSecret

	keep := func(typed []config.TypedSecret) error {
		handed = append(handed, typed...)

		return nil
	}

	// Act
	_, _, err := config.SaveEdit(config.Edit{Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: keep})

	// Assert
	saved := reread(t, files)
	if err != nil || len(handed) != 1 || handed[0].Key != config.KeyConfluenceToken ||
		handed[0].Address != confluenceURL || handed[0].Secret != typedToken || saved.Confluence.Token != "" {
		t.Errorf("SaveEdit = %v, handed %+v, file token %t; want the token handed for confluence.base_url alone",
			err, handed, saved.Confluence.Token != "")
	}
}

func TestAFileReachingConfluenceLoadsItsSection(t *testing.T) {
	t.Parallel()

	// Act
	cfg, err := config.Parse(strings.NewReader(confluenceHome))

	// Assert
	if err != nil || cfg.Confluence.BaseURL != confluenceURL || cfg.Confluence.Token != confluenceToken {
		t.Errorf("Parse = %v, Confluence %q; want its section read", err, cfg.Confluence.BaseURL)
	}
}

// containsKey reports keys naming key.
func containsKey(keys []string, key string) bool {
	return slices.Contains(keys, key)
}

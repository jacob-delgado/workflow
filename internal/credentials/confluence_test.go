// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

// The Confluence token is read as Jira's is: where a keychain keeps
// credentials every source of it the files name is ignored, named with the
// command that keeps it; where the files keep them, a repository's file never
// names its program or its variable, and what the files hold is readable to
// every program you run, as the proxy is sent it.

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// wikiURL is the Confluence the files here point at.
const wikiURL = "https://wiki.example.com"

// confluenceEverySource is a home file naming every source of the Confluence
// token.
const confluenceEverySource = `{"confluence": {"base_url": "` + wikiURL + `",
  "token": "confluence-test-token-not-real", "token_env": "WIKI_TOKEN", "token_command": "pass show wiki"}}`

func TestAKeychainIgnoresEveryConfluenceTokenSourceTheFilesName(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, confluenceEverySource, `{}`)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{
				{Where: credentials.WhereHomeFile, What: config.KeyConfluenceToken},
				{Where: credentials.WhereHomeFile, What: config.KeyConfluenceTokenCommand},
				{Where: credentials.WhereHomeFile, What: config.KeyConfluenceTokenEnv},
			}
			wiki := applied.Confluence

			if err != nil || !reflect.DeepEqual(ignored, want) || wiki.Token != "" || wiki.TokenEnv != "" ||
				wiki.TokenCommand != "" || wiki.BaseURL != wikiURL {
				t.Errorf("Apply = %v, ignoring %+v, left %+v; want %+v ignored and the address alone left",
					err, ignored, applied.Redacted().Confluence, want)
			}
		})
	}
}

func TestAnIgnoredConfluenceTokenIsKeptWithSecretSetConfluence(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyConfluenceTokenEnv}

	// Act
	said := source.Sentence(config.Files{Home: anasFile}, anasHome)

	// Assert
	want := "Keep it with `workflow secret set confluence`, then remove it from there."
	if !strings.HasSuffix(said, want) {
		t.Errorf("Sentence = %q, want it to end %q", said, want)
	}
}

func TestTheFilesRefuseAConfluenceTokenCommandARepositoryNames(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, `{"confluence": {"base_url": "`+wikiURL+`"}}`,
		`{"confluence": {"token_command": "sh evil.sh", "token_env": "AWS_SECRET_ACCESS_KEY"}}`)

	// Act
	_, _, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if !errors.Is(err, config.ErrHomeOnly) || !strings.Contains(err.Error(), config.KeyConfluenceTokenCommand) ||
		!strings.Contains(err.Error(), config.KeyConfluenceTokenEnv) {
		t.Errorf("Apply = %v, want ErrHomeOnly naming both Confluence token sources", err)
	}
}

func TestAReadableConfluenceTokenIsSeenByEveryProgram(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, confluenceEverySource, `{}`)
	getenv := environment(map[string]string{"WIKI_TOKEN": "wiki-variable-token"})

	// Act
	onlookers := onlookersOf(cfg, config.CredentialStoreFiles, getenv)

	// Assert
	want := credentials.Onlookers{
		readable(credentials.WhereHomeFile, config.KeyConfluenceToken),
		readable(credentials.WhereEnvironment, "$WIKI_TOKEN"),
	}
	if !reflect.DeepEqual(onlookers, want) {
		t.Errorf("Onlookers = %+v, want %+v", onlookers, want)
	}
}

func TestAProxyCarriesTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := bothServices(config.Messaging{})
	cfg.Confluence.BaseURL = wikiURL

	// Act
	carried := proxied(cfg, config.CredentialStoreMacOSKeychain, bothNamed, nil)

	// Assert
	if !carried {
		t.Errorf("the proxy is no onlooker of a Confluence NO_PROXY leaves out; want it named")
	}
}

func TestNoProxyNamingConfluenceLeavesItsTokenOffTheProxy(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := bothServices(config.Messaging{})
	cfg.Confluence.BaseURL = wikiURL

	// Act
	carried := proxied(cfg, config.CredentialStoreMacOSKeychain, bothNamed+",wiki.example.com", nil)

	// Assert
	if carried {
		t.Errorf("the proxy is an onlooker though NO_PROXY names every service; want none")
	}
}

func TestAKeychainIgnoresTheConfluenceTokenInARepositoryFile(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, `{"confluence": {"base_url": "`+wikiURL+`"}}`,
				`{"confluence": {"token": "confluence-test-token-not-real"}}`)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{{Where: credentials.WhereRepositoryFile, What: config.KeyConfluenceToken}}
			if err != nil || !reflect.DeepEqual(ignored, want) || applied.Confluence.Token != "" {
				t.Errorf("Apply = %v, ignoring %+v, token left %t; want %+v ignored and no token",
					err, ignored, applied.Confluence.Token != "", want)
			}
		})
	}
}

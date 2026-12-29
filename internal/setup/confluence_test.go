// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup_test

// Confluence in the first run: its token checked against Confluence and kept
// as Jira's is, in the keychain item for its address where there is one.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// confluenceAddress is the Confluence a setup is answered with.
const confluenceAddress = "https://wiki.example.com"

// typedConfluenceToken is the Confluence token typed at the setup.
const typedConfluenceToken = "typed-confluence-token"

// confluenceItem is the keychain item the token for confluenceAddress is
// kept in.
const confluenceItem keychain.Service = "workflow-confluence " + confluenceAddress

// itemsKeychain is a keychain that keeps each secret under its item.
type itemsKeychain map[keychain.Service]string

// store keeps secret under service.
func (k itemsKeychain) store(_ context.Context, service keychain.Service, secret string) error {
	k[service] = secret

	return nil
}

// withConfluence is request with Confluence's address and token answered.
func withConfluence(request setup.Request, token config.Secret) setup.Request {
	request.Answers.Confluence = config.Confluence{BaseURL: confluenceAddress, Token: token}

	return request
}

// writtenFile is the file at path, as written and as loaded.
func writtenFile(t *testing.T, path string) (string, config.Config) {
	t.Helper()

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading what was written: %v", err)
	}

	file, _, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("loading what was written: %v", err)
	}

	return string(contents), file.Config
}

func TestCheckConfluenceNamesWhomTheTokenSignsInAs(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		body, want string
	}{
		"a display name and a login": {
			body: `{"type":"known","username":"ana","displayName":"Ana Example"}`,
			want: "Ana Example (ana)",
		},
		"a login alone": {body: `{"type":"known","username":"ana","displayName":""}`, want: "ana"},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var sent string

			doer := jiraAnswering(http.StatusOK, tt.body, &sent)
			settings := config.Confluence{BaseURL: confluenceAddress, Token: typedConfluenceToken}

			// Act
			who, err := setup.CheckConfluence(t.Context(), doer, settings)

			// Assert
			if err != nil || who != tt.want || sent != "Bearer "+typedConfluenceToken {
				t.Errorf("CheckConfluence = %q, %v, sending %q; want %q over the token", who, err, sent, tt.want)
			}
		})
	}
}

func TestCheckConfluenceRefusesATokenConfluenceTurnsDown(t *testing.T) {
	t.Parallel()

	// Arrange
	doer := jiraAnswering(http.StatusUnauthorized, `{"message":"no"}`, nil)
	settings := config.Confluence{BaseURL: confluenceAddress, Token: typedConfluenceToken}

	// Act
	_, err := setup.CheckConfluence(t.Context(), doer, settings)

	// Assert
	if err == nil || !setup.Keepable(err) || strings.Contains(err.Error(), typedConfluenceToken) {
		t.Errorf("CheckConfluence = %v, want a refusal that may be kept anyway, naming no token", err)
	}
}

func TestAConfluenceAddressThatIsNoneIsNeverKept(t *testing.T) {
	t.Parallel()

	for name, address := range map[string]string{
		"no address":  "wiki.example.com",
		"a login":     "https://ana:sekret@wiki.example.com",
		"plain http":  "http://wiki.example.com",
		"with a hash": "https://wiki.example.com/#x",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			settings := config.Confluence{BaseURL: address, Token: typedConfluenceToken}

			// Act
			_, err := setup.CheckConfluence(t.Context(), acceptingJira(), settings)

			// Assert
			if err == nil || setup.Keepable(err) || strings.Contains(err.Error(), "sekret") {
				t.Errorf("CheckConfluence(%q) = %v, want a refusal never kept, quoting no login", address, err)
			}
		})
	}
}

func TestAConfluenceTokenIsKeptInTheItemForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := itemsKeychain{}
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = kept.store

	// Act
	written, err := guide.Write(t.Context(), withConfluence(answered(), typedConfluenceToken))
	// Assert
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	contents, cfg := writtenFile(t, written.Path)
	if strings.Contains(contents, typedConfluenceToken) || cfg.Confluence.BaseURL != confluenceAddress {
		t.Errorf("the file holds %+v:\n%s\nwant Confluence's address and no token", cfg.Confluence, contents)
	}

	if kept[confluenceItem] != typedConfluenceToken || kept[jiraItem] != typedToken {
		t.Errorf("the keychain kept %v, want each token under its own address's item", kept)
	}
}

func TestAConfluenceTokenGoesInTheFileWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())

	// Act
	written, err := guide.Write(t.Context(), withConfluence(answered(), typedConfluenceToken))
	// Assert
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	if _, cfg := writtenFile(t, written.Path); cfg.Confluence.Token != typedConfluenceToken {
		t.Errorf("the file's Confluence is %+v, want the typed token in it", cfg.Confluence)
	}
}

func TestAConfluenceAnsweredWithNoTokenLeavesTheKeychainAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := itemsKeychain{}
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = kept.store

	// Act
	written, err := guide.Write(t.Context(), withConfluence(answered(), ""))
	// Assert
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	if _, cfg := writtenFile(t, written.Path); cfg.Confluence.BaseURL != confluenceAddress {
		t.Errorf("the file's Confluence is %+v, want its address", cfg.Confluence)
	}

	if _, stored := kept[confluenceItem]; stored {
		t.Errorf("the keychain kept %v, want nothing under %q, which a blank token would replace", kept,
			confluenceItem)
	}
}

func TestABlankConfluenceAddressLeavesConfluenceOut(t *testing.T) {
	t.Parallel()

	// Arrange
	home := config.Default()
	home.Confluence = config.Confluence{BaseURL: "https://home.example.com"}
	answers := setup.Answers{Confluence: config.Confluence{BaseURL: "", Token: typedConfluenceToken}}

	// Act
	cfg := answers.Over(home)

	// Assert
	if cfg.Confluence != home.Confluence {
		t.Errorf("Over = %+v, want the home file's Confluence kept", cfg.Confluence)
	}
}

func TestAConfluenceTokenTheKeychainRefusesTakesTheWriteBack(t *testing.T) {
	t.Parallel()

	// Arrange
	undone := false
	undo := func() error {
		undone = true

		return nil
	}
	answered := config.Confluence{BaseURL: confluenceAddress, Token: typedConfluenceToken}

	// Act
	err := setup.KeepSecrets(t.Context(), refusingKeychain, undo, []setup.Secret{setup.ConfluenceSecret(answered)})

	// Assert
	if !errors.Is(err, errKeychainLocked) || !undone {
		t.Errorf("KeepSecrets = %v, undone %t; want the keychain's refusal and the write taken back", err,
			undone)
	}
}

func TestKeepSecretsRefusesAnEmptyConfluenceTokenUnasked(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := itemsKeychain{}
	undone := false
	undo := func() error {
		undone = true

		return nil
	}

	// Act
	err := setup.KeepSecrets(t.Context(), kept.store, undo,
		[]setup.Secret{setup.ConfluenceSecret(config.Confluence{BaseURL: confluenceAddress})})

	// Assert
	if !errors.Is(err, setup.ErrNoToken) || !undone || len(kept) != 0 {
		t.Errorf("KeepSecrets = %v, undone %t, kept %v; want ErrNoToken, the write taken back and "+
			"nothing kept", err, undone, kept)
	}
}

func TestWriteLeavesNoFileWhereTheKeychainRefusesTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = refusingKeychain
	request := withConfluence(setup.Request{}, typedConfluenceToken)

	// Act
	_, err := guide.Write(t.Context(), request)

	// Assert
	_, statErr := os.Stat(guide.Where.Path())
	if !errors.Is(err, errKeychainLocked) || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Write = %v (stat %v), want the keychain's refusal and no file left", err, statErr)
	}
}

func TestAGuideChecksConfluenceOverItsOwnTransport(t *testing.T) {
	t.Parallel()

	// Arrange
	var sent string

	guide := guideIn(t, jiraAnswering(http.StatusUnauthorized, `{}`, nil))
	guide.Confluence = jiraAnswering(http.StatusOK, `{"type":"known","username":"ana","displayName":"Ana Example"}`, &sent)
	settings := config.Confluence{BaseURL: confluenceAddress, Token: typedConfluenceToken}

	// Act
	who, err := guide.CheckConfluence(t.Context(), settings)

	// Assert
	if err != nil || who != "Ana Example (ana)" || sent != "Bearer "+typedConfluenceToken {
		t.Errorf("CheckConfluence = %q, %v, sending %q; want Ana over Confluence's transport", who, err, sent)
	}
}

func TestWriteSaysTheKeychainKeptAConfluenceTokenAnsweredAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := itemsKeychain{}
	guide := guideIn(t, acceptingJira())
	guide.StoreSecret = kept.store
	request := withConfluence(setup.Request{}, typedConfluenceToken)

	// Act
	written, err := guide.Write(t.Context(), request)

	// Assert
	if err != nil || !written.Keychain || kept[confluenceItem] != typedConfluenceToken {
		t.Errorf("Write = %+v, %v, the keychain kept %v; want it to say the keychain kept the Confluence token",
			written, err, kept)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

// A Jira token typed into Settings where a keychain keeps credentials is
// kept in the keychain item for the address it is for, and the file saved
// holds none: so a repository that points Jira at another address gets a
// token of its own without one ever landing in its file.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// errKeychainLocked is a keychain that would not keep what it was handed.
var errKeychainLocked = errors.New("the keychain is locked")

// keptTokens is a fake keychain: what it was handed, by the item for each
// typed secret's key and address.
type keptTokens map[keychain.Service]string

// keep keeps each typed Jira token in the item for its address.
func (k keptTokens) keep(typed []config.TypedSecret) error {
	for _, secret := range typed {
		k[keychain.JiraToken(secret.Address)] = secret.Secret.Reveal()
	}

	return nil
}

// otherAddressRepo is a repository's file pointing Jira at another address.
const otherAddressRepo = `{"jira": {"base_url": "` + otherJiraURL + `"}}`

func TestSettingsKeepsATypedTokenInTheKeychainItemForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readLayered(t, otherAddressRepo)
	edited := read.Redacted()
	edited.Jira.Token = typedToken
	kept := keptTokens{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	written, readErr := os.ReadFile(files.Repo)
	if err != nil || readErr != nil || strings.Contains(string(written), typedToken) {
		t.Fatalf("SaveEdit = %v; the repository's file holds %q (%v); want it saved without the token",
			err, written, readErr)
	}

	if saved := reread(t, files); saved.Jira.Token != "" {
		t.Error("the saved files hold a token; want the keychain to keep it alone")
	}

	if len(kept) != 1 || kept["workflow-jira "+otherJiraURL] != typedToken {
		t.Errorf("the keychain kept %d items, the typed token for the repository's address %t; want that alone",
			len(kept), kept["workflow-jira "+otherJiraURL] == typedToken)
	}
}

func TestSettingsMovesATypedTokenOutOfTheHomeFileIntoTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readHome(t)
	edited := read.Redacted()
	edited.Jira.Token = typedToken
	kept := keptTokens{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	saved := reread(t, files)
	if err != nil || saved.Jira.Token != "" || kept["workflow-jira "+jiraURL] != typedToken {
		t.Errorf("SaveEdit = %v; the home file holds a token %t; want the typed token in the keychain alone",
			err, saved.Jira.Token != "")
	}
}

func TestSettingsKeepsAStoredTokenLeftMaskedWhereItWas(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readHome(t)
	edited := read.Redacted()
	edited.Jira.Project = ossProject
	kept := keptTokens{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	if saved := reread(t, files); err != nil || saved.Jira.Token.Reveal() != homeToken || len(kept) != 0 {
		t.Errorf("SaveEdit = %v; the token kept in the file %t, the keychain handed %d; want it left in the file",
			err, saved.Jira.Token.Reveal() == homeToken, len(kept))
	}
}

func TestSettingsTouchesNoKeychainWhenAnotherCredentialIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readLayered(t, otherAddressRepo)
	edited := read.Redacted()
	edited.Jira.Token, edited.Forge.Token = typedToken, typedToken
	kept := keptTokens{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	if !errors.Is(err, config.ErrCredentialInRepository) || len(kept) != 0 {
		t.Errorf("SaveEdit = %v, the keychain handed %d; want the forge token refused before the keychain is touched",
			err, len(kept))
	}
}

func TestSettingsTouchesNoKeychainWhenAHomeOnlySettingIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readLayered(t, otherAddressRepo)
	edited := read.Redacted()
	edited.Jira.Token, edited.Taskwarrior.Program = typedToken, taskProgram
	kept := keptTokens{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	if !errors.Is(err, config.ErrHomeOnly) || len(kept) != 0 {
		t.Errorf("SaveEdit = %v, the keychain handed %d; want the Task program refused before the keychain is "+
			"touched", err, len(kept))
	}
}

func TestSettingsTouchesNoKeychainOverFilesChangedSinceTheRead(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readHome(t)
	edited := read.Redacted()
	edited.Jira.Token = typedToken
	kept := keptTokens{}

	err := os.WriteFile(files.Home, []byte(`{"jira": {"project": "ELSE"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("changing the file: %v", err)
	}

	// Act
	_, _, err = config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	if !errors.Is(err, config.ErrChangedOnDisk) || len(kept) != 0 {
		t.Errorf("SaveEdit = %v, the keychain handed %d; want ErrChangedOnDisk and the keychain untouched",
			err, len(kept))
	}
}

func TestSettingsWritesNothingWhenTheKeychainKeepsNoToken(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readHome(t)
	edited := read.Redacted()
	edited.Jira.Token = typedToken
	refusing := func([]config.TypedSecret) error { return errKeychainLocked }

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: refusing,
	})

	// Assert
	saved := reread(t, files)
	if !errors.Is(err, config.ErrTokenNotKept) || !errors.Is(err, errKeychainLocked) ||
		strings.Contains(err.Error(), typedToken) || saved.Jira.Token.Reveal() != homeToken {
		t.Errorf("SaveEdit = %v; the home file still holds its token %t; want ErrTokenNotKept naming no token, "+
			"nothing written", err, saved.Jira.Token.Reveal() == homeToken)
	}
}

// slackUserJiraHome is a home file with Jira at jiraURL that keeps a Slack
// user token's secrets itself.
const slackUserJiraHome = `{"jira": {"base_url": "` + jiraURL + `", "token": "` + homeToken + `"},
  "messaging": {"client_id": "1.2", "client_secret": "client-secret-home", "refresh_token": "xoxe-1-home"}}`

func TestSettingsTouchesNoKeychainWhenATypedSlackSecretIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, slackUserJiraHome, otherAddressRepo)

	read, revision, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("reading the layers: %v", err)
	}

	edited := read.Redacted()
	edited.Jira.Token, edited.Messaging.RefreshToken = typedToken, typedRefresh
	kept := keptTokens{}
	place := func(config.Config) error { return nil }

	// Act
	_, _, err = config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited,
		PlaceSlackCredentials: place, KeepSecrets: kept.keep,
	})

	// Assert
	if !errors.Is(err, config.ErrCredentialInRepository) || len(kept) != 0 {
		t.Errorf("SaveEdit = %v, the keychain handed %d; want the Slack refresh token refused before the "+
			"keychain is touched", err, len(kept))
	}
}

// projectAlone is a file naming a Jira project and no Jira address.
const projectAlone = `{"jira": {"project": "OSS"}}`

func TestKeepSecretsWithAndWithoutAnAddress(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		home     string
		wantErr  error
		wantKept int
	}{
		"a token for an address": {home: `{"jira": {"base_url": "` + jiraURL + `"}}`, wantKept: 1},
		"a token for no address": {home: projectAlone, wantErr: config.ErrNoAddress},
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
			edited.Jira.Token = typedToken
			kept := keptTokens{}

			// Act
			_, _, err = config.SaveEdit(config.Edit{
				Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
			})

			// Assert
			written, readErr := os.ReadFile(files.Home)
			if !errors.Is(err, tt.wantErr) || len(kept) != tt.wantKept || readErr != nil ||
				strings.Contains(string(written), typedToken) {
				t.Errorf("SaveEdit = %v, kept %d, the file holds the token %t; want %v, %d kept, and none in the file",
					err, len(kept), strings.Contains(string(written), typedToken), tt.wantErr, tt.wantKept)
			}
		})
	}
}

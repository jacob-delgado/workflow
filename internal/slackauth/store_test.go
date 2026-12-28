// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package slackauth_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/slackauth"
)

// inTheFile is what the configuration file's store says of where it keeps them.
const inTheFile = "file"

// configFile writes a configuration file holding contents and returns its path.
func configFile(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), config.FileName)

	err := os.WriteFile(path, []byte(contents), config.FileMode)
	if err != nil {
		t.Fatalf("writing the configuration: %v", err)
	}

	return path
}

func TestTheFileStoreKeepsThePairAndEverythingElse(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, `{"jira": {"base_url": "https://jira.example.com"},`+
		` "messaging": {"kind": "slack", "client_id": "`+clientID+`", "channel": "#dev"}}`)
	store := slackauth.FileStore(config.SaveLocks{}, config.Files{Repo: path})
	pair := pairExpiringIn(0)

	// Act
	err := store.Save(t.Context(), pair)
	// Assert
	if err != nil {
		t.Fatalf("Save = %v", err)
	}

	loaded, err := store.Load(t.Context())
	if err != nil || loaded != pair {
		t.Errorf("Load = %+v, %v; want the pair saved", loaded, err)
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil || cfg.Jira.BaseURL != "https://jira.example.com" || cfg.Messaging.Channel != "#dev" ||
		cfg.Messaging.ClientID != clientID {
		t.Errorf("the file reads %+v, %v; want the rest of it as it was", cfg, err)
	}
}

func TestAFileStoreWithNothingSavedSaysToLogIn(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, `{"messaging": {"kind": "slack", "client_id": "`+clientID+`"}}`)

	// Act
	_, err := slackauth.FileStore(config.SaveLocks{}, config.Files{Repo: path}).Load(t.Context())

	// Assert
	if !errors.Is(err, slackauth.ErrNotLoggedIn) {
		t.Errorf("Load = %v, want %v", err, slackauth.ErrNotLoggedIn)
	}
}

func TestTheKeychainStoreKeepsThePair(t *testing.T) {
	t.Parallel()

	// Arrange
	store := slackauth.KeychainStore(emptyKeychain(t), config.SaveLocks{}, config.Files{})
	pair := pairExpiringIn(0)

	// Act
	err := store.Save(t.Context(), pair)
	// Assert
	if err != nil {
		t.Fatalf("Save = %v", err)
	}

	loaded, err := store.Load(t.Context())
	if err != nil || loaded != pair {
		t.Errorf("Load = %+v, %v; want the pair saved", loaded, err)
	}
}

func TestThePairKeptWithNoExpiryReadsBackWithNone(t *testing.T) {
	t.Parallel()

	// Arrange
	store := slackauth.KeychainStore(emptyKeychain(t), config.SaveLocks{}, config.Files{})
	pair := startingPair()
	pair.ExpiresAt = time.Time{}

	err := store.Save(t.Context(), pair)
	if err != nil {
		t.Fatalf("Save = %v", err)
	}

	// Act
	loaded, err := store.Load(t.Context())

	// Assert
	if err != nil || loaded != pair || !loaded.ExpiresAt.IsZero() {
		t.Errorf("Load = %+v, %v; want the pair back with no expiry", loaded, err)
	}
}

func TestAKeychainEntryMissingItsSecretsSaysToLogIn(t *testing.T) {
	t.Parallel()

	for name, entry := range map[string]string{
		"empty":            `{}`,
		"null":             `null`,
		"no refresh token": `{"access_token":"xoxe.xoxp-1-x"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			item := emptyKeychain(t)

			err := item.Store(t.Context(), entry)
			if err != nil {
				t.Fatalf("Store = %v", err)
			}

			// Act
			_, err = slackauth.KeychainStore(item, config.SaveLocks{}, config.Files{}).Load(t.Context())

			// Assert
			if !errors.Is(err, slackauth.ErrNotLoggedIn) {
				t.Errorf("Load = %v, want ErrNotLoggedIn", err)
			}
		})
	}
}

func TestAKeychainEntryHoldingItsPairAloneLoads(t *testing.T) {
	t.Parallel()

	// Arrange
	item := emptyKeychain(t)

	err := item.Store(t.Context(), `{"refresh_token":"`+oldRefresh+`","access_token":"`+oldAccess+`","expires_at":""}`)
	if err != nil {
		t.Fatalf("Store = %v", err)
	}

	// Act
	loaded, err := slackauth.KeychainStore(item, config.SaveLocks{}, config.Files{}).Load(t.Context())

	// Assert
	want := slackauth.Credentials{RefreshToken: oldRefresh, AccessToken: oldAccess}
	if err != nil || loaded != want {
		t.Errorf("Load = %+v, %v; want %+v, with no client secret to ask for", loaded, err, want)
	}
}

func TestTheKeychainKeepsThePairAndNothingElse(t *testing.T) {
	t.Parallel()

	// Arrange
	item := emptyKeychain(t)
	store := slackauth.KeychainStore(item, config.SaveLocks{}, config.Files{})

	// Act
	err := store.Save(t.Context(), startingPair())

	// Assert
	line, readErr := item.Read(t.Context())
	if err != nil || readErr != nil || strings.Contains(line, "client_secret") || !strings.Contains(line, oldRefresh) {
		t.Errorf("Save = %v, the keychain holds %q (%v); want the pair and no client secret", err, line, readErr)
	}
}

func TestAFileHoldingItsPairAloneLoads(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, `{"messaging": {"kind": "slack", "client_id": "`+clientID+`", "refresh_token": "`+
		oldRefresh+`", "access_token": "`+oldAccess+`"}}`)

	// Act
	loaded, err := slackauth.FileStore(config.SaveLocks{}, config.Files{Home: path}).Load(t.Context())

	// Assert
	want := slackauth.Credentials{RefreshToken: oldRefresh, AccessToken: oldAccess}
	if err != nil || loaded != want {
		t.Errorf("Load = %+v, %v; want %+v, with no client secret to ask for", loaded, err, want)
	}
}

// homeHolding is a home file whose Slack app is named, holding the user
// token's secrets when held says so, beneath a repository file setting only a
// Jira project.
func homeHolding(t *testing.T, held bool) config.Files {
	t.Helper()

	secrets := ""
	if held {
		secrets = `, "refresh_token": "` + oldRefresh + `"`
	}

	return config.Files{
		Home: configFile(t, `{"messaging": {"kind": "slack", "client_id": "`+clientID+`", "channel": "#dev"`+secrets+`}}`),
		Repo: configFile(t, `{"jira": {"project": "OSS"}}`),
	}
}

func TestTheUserTokenStaysInTheHomeFileBeneathARepositoryFile(t *testing.T) {
	t.Parallel()

	for name, held := range map[string]bool{"a refreshed pair": true, "a first login": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := homeHolding(t, held)

			// Act
			err := slackauth.FileStore(config.SaveLocks{}, files).Save(t.Context(), pairExpiringIn(0))

			// Assert
			home, homeErr := os.ReadFile(files.Home)
			repo, repoErr := os.ReadFile(files.Repo)

			if err != nil || homeErr != nil || repoErr != nil {
				t.Fatalf("Save = %v; reading the files: %v, %v", err, homeErr, repoErr)
			}

			if !strings.Contains(string(home), oldRefresh) || strings.Contains(string(repo), oldRefresh) {
				t.Errorf("home holds %s\nrepository holds %s\nwant the token at home alone", home, repo)
			}
		})
	}
}

func TestSecretsTheRepositoryFileHoldsStayThereAndItStaysAnOverlay(t *testing.T) {
	t.Parallel()

	// Arrange
	files := config.Files{
		Home: configFile(t, `{"messaging": {"kind": "slack", "client_id": "`+clientID+`", "channel": "#dev"}}`),
		Repo: configFile(t, `{"messaging": {"refresh_token": "old-refresh"}}`),
	}

	// Act
	err := slackauth.FileStore(config.SaveLocks{}, files).Save(t.Context(), pairExpiringIn(0))

	// Assert
	repo, readErr := os.ReadFile(files.Repo)
	if err != nil || readErr != nil {
		t.Fatalf("Save = %v; reading the repository file: %v", err, readErr)
	}

	if !strings.Contains(string(repo), oldRefresh) || strings.Contains(string(repo), "timing") {
		t.Errorf("the repository file holds %s; want the new pair in it and nothing it inherits", repo)
	}
}

func TestAHomeFileNamingATokenCommandStillKeepsThePair(t *testing.T) {
	t.Parallel()

	// Arrange
	files := config.Files{
		Home: configFile(t, `{"jira": {"base_url": "https://jira.example.com", "token_command": "pass show jira"},`+
			` "messaging": {"kind": "slack", "client_id": "`+clientID+`", "channel": "#dev"}}`),
		Repo: configFile(t, `{"jira": {"project": "OSS"}}`),
	}

	// Act
	err := slackauth.FileStore(config.SaveLocks{}, files).Save(t.Context(), pairExpiringIn(0))

	// Assert
	cfg, _, loadErr := config.LoadLayersAt(files)
	if err != nil || loadErr != nil || cfg.Messaging.RefreshToken.Reveal() != oldRefresh ||
		cfg.Jira.TokenCommand != "pass show jira" {
		t.Errorf("Save = %v; loaded %+v (%v); want the pair kept beside the home file's token_command",
			err, cfg.Redacted().Messaging, loadErr)
	}
}

// notAConfiguration is a configuration file cut short, which no JSON reader
// can read.
const notAConfiguration = `{"messaging": {"kind": "slack", "refresh_token": "xoxe-1-x"`

func TestAFileStoreReportsAFileThatIsNoConfiguration(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, notAConfiguration)

	// Act
	_, err := slackauth.FileStore(config.SaveLocks{}, config.Files{Home: path}).Load(t.Context())

	// Assert
	if err == nil || errors.Is(err, slackauth.ErrNotLoggedIn) || !strings.Contains(err.Error(), path) {
		t.Errorf("Load = %v, want the file %s named as one it could not read, not a missing login", err, path)
	}
}

func TestAFileStoreHoldingAnAccessTokenWithoutItsRefreshTokenSaysToLogIn(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, `{"messaging": {"kind": "slack", "client_id": "`+clientID+`", "access_token": "xoxe.xoxp-1-x"}}`)

	// Act
	_, err := slackauth.FileStore(config.SaveLocks{}, config.Files{Home: path}).Load(t.Context())

	// Assert
	if !errors.Is(err, slackauth.ErrNotLoggedIn) {
		t.Errorf("Load = %v, want %v", err, slackauth.ErrNotLoggedIn)
	}
}

func TestAFileStoreWritesNothingOverAFileThatIsNoConfiguration(t *testing.T) {
	t.Parallel()

	// Arrange
	path := configFile(t, notAConfiguration)

	// Act
	err := slackauth.FileStore(config.SaveLocks{}, config.Files{Home: path}).Save(t.Context(), pairExpiringIn(0))

	// Assert
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("Save = %v, want %v", err, config.ErrInvalid)
	}

	left, readErr := os.ReadFile(path)
	if readErr != nil || string(left) != notAConfiguration {
		t.Errorf("the file holds %q (%v), want it left as it was", left, readErr)
	}
}

// errDiskFull is a store's save that fails every time.
var errDiskFull = errors.New("no space left on device")

func TestAPairNotKeptSaysToLogInAgain(t *testing.T) {
	t.Parallel()

	// Arrange
	store := slackauth.NewStore(inTheFile,
		func(context.Context) (slackauth.Credentials, error) { return pairExpiringIn(0), nil },
		func(context.Context, slackauth.Credentials) error { return errDiskFull }, takesAWrite)

	// Act
	err := store.Keep(t.Context(), pairExpiringIn(time.Hour))

	// Assert
	if !errors.Is(err, slackauth.ErrNotKept) || !strings.Contains(err.Error(), "run `workflow slack login` again") ||
		strings.Contains(err.Error(), "reinstall") {
		t.Errorf("Keep = %v, want %v saying to log in again, with no app to reinstall", err, slackauth.ErrNotKept)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

// A Jira token typed into the web's Settings, where a keychain keeps
// credentials, is kept in the keychain item for the home file's address, and
// the repository's file holds none; a repository pointing Jira at another
// address never chooses where a token typed is sent, so that save is
// refused; and a read there shows no source of the token the files hold.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// The addresses and tokens a repository moving Jira is saved with.
const (
	homeJiraAddress   = "https://jira.example.com"
	movedJiraAddress  = "https://jira.other.example"
	homeFileJiraToken = "home-jira-token-1111"
	typedForMovedJira = "typed-jira-token-2222"
)

// errKeychainRefused is a keychain that would not keep a token.
var errKeychainRefused = errors.New("the keychain is locked")

// movedJiraServed serves a repository whose file points Jira at another
// address than the home file's, under the macOS keychain, keeping a typed
// token through keep.
func movedJiraServed(
	t *testing.T, keep func(ctx context.Context, typed []config.TypedSecret) error,
) (http.Handler, config.Config) {
	t.Helper()

	return jiraServed(t, `{"jira": {"base_url": "`+movedJiraAddress+`"}}`, keep)
}

// jiraServed serves a repository whose file holds repo over a home file with
// a Jira token of its own, under the macOS keychain, keeping a typed token
// through keep.
func jiraServed(
	t *testing.T, repo string, keep func(ctx context.Context, typed []config.TypedSecret) error,
) (http.Handler, config.Config) {
	t.Helper()

	homeFile := filepath.Join(t.TempDir(), config.FileName)
	repoFile := filepath.Join(t.TempDir(), config.FileName)

	for path, contents := range map[string]string{
		homeFile: `{"jira": {"base_url": "` + homeJiraAddress + `", "token": "` + homeFileJiraToken + `"}}`,
		repoFile: repo,
	} {
		err := os.WriteFile(path, []byte(contents), config.FileMode)
		if err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: homeFile, Repo: repoFile})
	if err != nil {
		t.Fatalf("reading the layers: %v", err)
	}

	deps := webserver.Deps{KeepSecrets: keep, Credentials: config.CredentialStoreMacOSKeychain}

	return webtest.ServeWith(t, deps, cfg, webserver.Info{Version: webtest.TestVersion}), cfg
}

// keptIn is a keychain keeping each typed token in kept, by its item.
func keptIn(kept map[keychain.Service]string) func(context.Context, []config.TypedSecret) error {
	return func(_ context.Context, typed []config.TypedSecret) error {
		for _, secret := range typed {
			kept[keychain.JiraToken(secret.Address)] = secret.Secret.Reveal()
		}

		return nil
	}
}

// typingJiraToken is cfg with typedForMovedJira typed into its token.
func typingJiraToken(cfg config.Config) config.Config {
	cfg = cfg.Redacted()
	cfg.Jira.Token = typedForMovedJira

	return cfg
}

func TestATokenTypedForAMovedJiraIsRefusedNamingTheAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := map[keychain.Service]string{}
	handler, cfg := movedJiraServed(t, keptIn(kept))

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingJiraToken(cfg)))

	// Assert
	body := saved.Body.String()
	if saved.Code != http.StatusUnprocessableEntity || strings.Contains(body, typedForMovedJira) ||
		!strings.Contains(body, "jira.base_url") || !strings.Contains(body, "workflow secret set") || len(kept) != 0 {
		t.Errorf("status = %d, the keychain handed %d: %s; want 422 naming jira.base_url and the command, "+
			"nothing kept", saved.Code, len(kept), body)
	}

	if written, _ := os.ReadFile(cfg.Files.Repo); string(written) != `{"jira": {"base_url": "`+movedJiraAddress+`"}}` {
		t.Errorf("the repository's file holds %q; want it as it was", written)
	}
}

func TestATokenTheKeychainWillNotKeepIsRefusedWithoutIt(t *testing.T) {
	t.Parallel()

	// Arrange
	const repo = `{"jira": {"project": "OSS"}}`

	handler, cfg := jiraServed(t, repo, func(context.Context, []config.TypedSecret) error { return errKeychainRefused })

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, typingJiraToken(cfg)))

	// Assert
	if saved.Code != http.StatusUnprocessableEntity || strings.Contains(saved.Body.String(), typedForMovedJira) ||
		!strings.Contains(saved.Body.String(), "keychain did not keep") {
		t.Errorf("status = %d: %s; want 422 saying the keychain kept no token, naming none",
			saved.Code, saved.Body.String())
	}

	if written, _ := os.ReadFile(cfg.Files.Repo); string(written) != repo {
		t.Errorf("the repository's file holds %q; want it as it was", written)
	}
}

func TestATypedTokenWithNoAddressIsUnprocessable(t *testing.T) {
	t.Parallel()

	// Arrange
	kept := map[keychain.Service]string{}
	handler, cfg := jiraServed(t, `{"jira": {"project": "OSS"}}`, keptIn(kept))
	edited := typingJiraToken(cfg)
	edited.Jira.BaseURL = ""

	// Act
	saved := webtest.PutConfig(t, handler, webtest.Marshal(t, edited))

	// Assert
	if saved.Code != http.StatusUnprocessableEntity || !strings.Contains(saved.Body.String(), "no address") ||
		strings.Contains(saved.Body.String(), typedForMovedJira) || len(kept) != 0 {
		t.Errorf("status = %d: %s, kept %d; want 422 asking for an address first, nothing kept",
			saved.Code, saved.Body.String(), len(kept))
	}
}

func TestWebConfigReadAfterAHandEditShowsNoSourceTheKeychainIgnores(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, cfg := jiraServed(t, `{"jira": {"base_url": "`+movedJiraAddress+`"}}`, keptIn(map[keychain.Service]string{}))

	err := os.WriteFile(cfg.Files.Repo, []byte(`{"jira": {"base_url": "`+movedJiraAddress+`", "token": "`+
		typedForMovedJira+`"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("editing the repository's file: %v", err)
	}

	// Act
	read := webtest.Get(t, handler, "/api/config")

	// Assert
	shown := webtest.Decode[map[string]any](t, read)
	jira, _ := shown["jira"].(map[string]any)

	if read.Code != http.StatusOK || jira["token"] != "" || jira["base_url"] != movedJiraAddress {
		t.Errorf("GET /api/config = %d, jira %v; want the hand edit taken up and no token shown", read.Code, jira)
	}
}

func TestAStoreNoOneLookedForIsNoSetupOffered(t *testing.T) {
	t.Parallel()

	// Arrange
	world := webserver.World{Config: config.Default(), Info: webserver.Info{Version: webtest.TestVersion}}
	handler := webtest.ServeWorld(t, world, fstest.MapFS{})

	// Act
	offered := webtest.Get(t, handler, setupPath)

	// Assert
	if offered.Code != http.StatusInternalServerError {
		t.Errorf("GET %s = %d: %s; want 500, no store named", setupPath, offered.Code, offered.Body.String())
	}
}

func TestTheSetupOfferSpellsEachStoreAsTheContractDoes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		store config.CredentialStore
		want  api.CredentialStore
	}{
		{store: config.CredentialStoreMacOSKeychain, want: api.CredentialStoreKeychain},
		{store: config.CredentialStoreSecretService, want: api.CredentialStoreSecretService},
		{store: config.CredentialStoreFiles, want: api.CredentialStoreFiles},
	}

	for _, tt := range cases {
		t.Run(string(tt.want), func(t *testing.T) {
			t.Parallel()

			// Arrange
			deps := webtest.FilledDeps()
			deps.Credentials = tt.store

			// Act
			offer := webtest.Decode[api.SetupOffer](t, webtest.Get(t, webtest.Serve(t, deps, config.Default()), setupPath))

			// Assert
			if offer.CredentialStore != tt.want {
				t.Errorf("credential_store = %q, want %q", offer.CredentialStore, tt.want)
			}
		})
	}
}

func TestATokenProgramInARepositoryIsUnprocessableWhereThereIsNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	homeFile := filepath.Join(t.TempDir(), config.FileName)
	repoFile := filepath.Join(t.TempDir(), config.FileName)

	for path, contents := range map[string]string{
		homeFile: `{"jira": {"base_url": "` + homeJiraAddress + `"}}`,
		repoFile: `{"jira": {"token_command": "sh evil.sh"}}`,
	} {
		err := os.WriteFile(path, []byte(contents), config.FileMode)
		if err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: homeFile, Repo: repoFile})
	if err != nil {
		t.Fatalf("reading the layers: %v", err)
	}

	handler := webtest.ServeWith(t, webserver.Deps{}, cfg, webserver.Info{Version: webtest.TestVersion})

	// Act
	read := webtest.Get(t, handler, "/api/config")

	// Assert
	if read.Code != http.StatusUnprocessableEntity || strings.Contains(read.Body.String(), "evil") {
		t.Errorf("GET /api/config = %d: %s; want 422, naming no program", read.Code, read.Body.String())
	}
}

// tokenSourcesServed serves a home file naming both sources of the Jira
// token, under the macOS keychain, which reads neither.
func tokenSourcesServed(t *testing.T) (http.Handler, string) {
	t.Helper()

	homeFile := filepath.Join(t.TempDir(), config.FileName)

	err := os.WriteFile(homeFile, []byte(`{"jira": {"base_url": "`+homeJiraAddress+
		`", "token_env": "JIRA_TOKEN", "token_command": "pass show jira"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing the home file: %v", err)
	}

	cfg, _, err := config.LoadLayersAt(config.Files{Home: homeFile})
	if err != nil {
		t.Fatalf("reading the home file: %v", err)
	}

	deps := webserver.Deps{
		KeepSecrets: keptIn(map[keychain.Service]string{}), Credentials: config.CredentialStoreMacOSKeychain,
	}

	return webtest.ServeWith(t, deps, cfg, webserver.Info{Version: webtest.TestVersion}), homeFile
}

func TestASaveOfWhatSettingsReadKeepsTheTokenSourcesUnderTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, homeFile := tokenSourcesServed(t)
	read := webtest.Get(t, handler, "/api/config")

	// Act
	saved := webtest.PutConfigOver(t, handler, read.Body.String(), read.Header().Get("ETag"))

	// Assert
	onDisk, _, err := config.LoadLayersAt(config.Files{Home: homeFile})
	if saved.Code != http.StatusOK || err != nil || onDisk.Jira.TokenEnv != "JIRA_TOKEN" ||
		onDisk.Jira.TokenCommand != "pass show jira" {
		t.Errorf("PUT /api/config = %d: %s; the file holds token_env %q, token_command %q (%v); want the save "+
			"made, both as the file held them", saved.Code, saved.Body.String(), onDisk.Jira.TokenEnv,
			onDisk.Jira.TokenCommand, err)
	}
}

func TestASaveNamingATokenSourceIsRefusedUnderTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, homeFile := tokenSourcesServed(t)
	read := webtest.Get(t, handler, "/api/config")
	edited := strings.Replace(read.Body.String(), `"token_env":"","user"`, `"token_env":"OTHER_TOKEN","user"`, 1)

	// Act
	saved := webtest.PutConfigOver(t, handler, edited, read.Header().Get("ETag"))

	// Assert
	written, err := os.ReadFile(homeFile)
	if saved.Code != http.StatusUnprocessableEntity || !strings.Contains(saved.Body.String(), "jira.token_env") ||
		err != nil || strings.Contains(string(written), "OTHER_TOKEN") {
		t.Errorf("PUT /api/config = %d: %s; the file holds %q (%v); want 422 naming jira.token_env, nothing "+
			"written", saved.Code, saved.Body.String(), written, err)
	}
}

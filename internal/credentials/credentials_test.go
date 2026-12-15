// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// jiraURL is the Jira every file here points at.
const jiraURL = "https://jira.example.com"

// keychains are the stores that keep credentials in a keychain.
func keychains() map[string]config.CredentialStore {
	return map[string]config.CredentialStore{
		"the macOS keychain": config.CredentialStoreMacOSKeychain,
		"the Secret Service": config.CredentialStoreSecretService,
	}
}

// layered loads home and repository files holding home and repo, each
// written to a directory of its own.
func layered(t *testing.T, home, repo string) config.Config {
	t.Helper()

	files := config.Files{Home: written(t, home), Repo: written(t, repo)}

	cfg, _, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading the layers: %v", err)
	}

	return cfg
}

// written is a configuration file holding contents, in a directory of its
// own.
func written(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), config.FileName)

	err := os.WriteFile(path, []byte(contents), config.FileMode)
	if err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}

	return path
}

// everySource is a home file naming every source of the Jira token, and a
// repository's file with a token of its own.
const (
	everySourceHome = `{"jira": {"base_url": "` + jiraURL + `", "token": "jira-token-home-1234",
	  "token_env": "JIRA_TOKEN", "token_command": "pass show jira"}}`
	tokenRepo = `{"jira": {"token": "jira-token-repo-5678"}}`
)

func TestApplyUnderTheKeychainIgnoresEveryJiraTokenSource(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, everySourceHome, tokenRepo)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{
				{Where: credentials.WhereHomeFile, What: config.KeyJiraToken},
				{Where: credentials.WhereHomeFile, What: config.KeyJiraTokenCommand},
				{Where: credentials.WhereHomeFile, What: config.KeyJiraTokenEnv},
				{Where: credentials.WhereRepositoryFile, What: config.KeyJiraToken},
			}
			if err != nil || !reflect.DeepEqual(ignored, want) {
				t.Errorf("Apply = %v, ignoring %+v; want %+v", err, ignored, want)
			}

			if jira := applied.Jira; jira.Token != "" || jira.TokenEnv != "" || jira.TokenCommand != "" ||
				jira.BaseURL != jiraURL {
				t.Errorf("Apply left %+v; want the address alone, no source of the token", applied.Redacted().Jira)
			}
		})
	}
}

func TestApplyWithoutAKeychainChangesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, everySourceHome, tokenRepo)

	// Act
	applied, ignored, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if err != nil || len(ignored) != 0 || !reflect.DeepEqual(applied, cfg) {
		t.Errorf("Apply = %v, ignoring %+v, changed %t; want the configuration as read, nothing ignored",
			err, ignored, !reflect.DeepEqual(applied, cfg))
	}
}

// programRepo is a repository's file naming the token's sources only the
// home file may.
const programRepo = `{"jira": {"token_command": "sh evil.sh", "token_env": "AWS_SECRET_ACCESS_KEY"}}`

func TestApplyRefusesATokenProgramInARepositoryUnderFiles(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, `{"jira": {"base_url": "`+jiraURL+`"}}`, programRepo)

	// Act
	_, _, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if !errors.Is(err, config.ErrHomeOnly) || !errors.Is(err, config.ErrInvalid) ||
		!strings.Contains(err.Error(), config.KeyJiraTokenCommand) ||
		!strings.Contains(err.Error(), config.KeyJiraTokenEnv) || !strings.Contains(err.Error(), cfg.Files.Repo) {
		t.Errorf("Apply = %v; want ErrHomeOnly naming both keys and %s", err, cfg.Files.Repo)
	}
}

func TestApplyIgnoresATokenProgramInARepositoryUnderTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, `{"jira": {"base_url": "`+jiraURL+`"}}`, programRepo)

	// Act
	applied, ignored, err := credentials.Apply(cfg, config.CredentialStoreMacOSKeychain)

	// Assert
	want := credentials.Ignored{
		{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenCommand},
		{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenEnv},
	}
	if err != nil || !reflect.DeepEqual(ignored, want) || applied.Jira.TokenCommand != "" {
		t.Errorf("Apply = %v, ignoring %+v, running %q; want both ignored, none run", err, ignored,
			applied.Jira.TokenCommand)
	}
}

func TestApplyRefusesAnUnknownStore(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := layered(t, everySourceHome, `{}`)

	// Act
	applied, _, err := credentials.Apply(cfg, config.CredentialStoreUnknown)

	// Assert
	if !errors.Is(err, credentials.ErrUnknownStore) || applied.Jira.Token != "" {
		t.Errorf("Apply = %v, holding a token %t; want ErrUnknownStore and nothing", err, applied.Jira.Token != "")
	}
}

func TestIgnoredInIsWhatApplyListsWithoutItsRefusal(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		store config.CredentialStore
		want  credentials.Ignored
	}{
		"on macOS": {config.CredentialStoreMacOSKeychain, credentials.Ignored{
			{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenCommand},
			{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenEnv},
		}},
		"on Linux with a Secret Service": {config.CredentialStoreSecretService, credentials.Ignored{
			{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenCommand},
			{Where: credentials.WhereRepositoryFile, What: config.KeyJiraTokenEnv},
		}},
		"the files, which Apply refuses here": {config.CredentialStoreFiles, nil},
		"a store no one looked for":           {config.CredentialStoreUnknown, nil},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, `{"jira": {"base_url": "`+jiraURL+`"}}`, programRepo)

			// Act
			ignored := credentials.IgnoredIn(cfg, test.store)

			// Assert
			if !reflect.DeepEqual(ignored, test.want) {
				t.Errorf("IgnoredIn = %+v; want %+v", ignored, test.want)
			}
		})
	}
}

// sourcesValued is a home file naming each source of the Jira token with the
// values given.
func sourcesValued(t *testing.T, token, variable, command string) string {
	t.Helper()

	jira := map[string]string{"base_url": jiraURL, "token": token, "token_env": variable, "token_command": command}

	encoded, err := json.Marshal(map[string]any{"jira": jira})
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}

	return string(encoded)
}

// Ana's home, the file in it, and a repository's file outside it, where the
// tests name a source.
const (
	anasHome = "/home/ana"
	anasFile = anasHome + "/.workflow.json"
	apiFile  = "/src/api/.workflow.json"
)

func TestIgnoredIsTheSameWhateverTheSecretValues(t *testing.T) {
	t.Parallel()

	// Arrange
	one := layered(t, sourcesValued(t, "token-one-1234567890", "VARIABLE_ONE", "program one"), tokenRepo)
	other := layered(t, sourcesValued(t, "token-two-0987654321", "VARIABLE_TWO", "program two"), tokenRepo)

	// Act
	_, firstIgnored, _ := credentials.Apply(one, config.CredentialStoreSecretService)
	_, secondIgnored, _ := credentials.Apply(other, config.CredentialStoreSecretService)

	// Assert
	files := config.Files{Home: anasFile, Repo: apiFile}
	if !reflect.DeepEqual(firstIgnored, secondIgnored) || len(firstIgnored) == 0 ||
		sentences(firstIgnored, files) != sentences(secondIgnored, files) {
		t.Errorf("ignored %+v and %+v; want the same list and the same words whatever the values",
			firstIgnored, secondIgnored)
	}
}

// sentences is every source in ignored in a person's words, one a line.
func sentences(ignored credentials.Ignored, files config.Files) string {
	lines := make([]string, 0, len(ignored))

	for _, source := range ignored {
		lines = append(lines, source.Sentence(files, anasHome))
	}

	return strings.Join(lines, "\n")
}

func FuzzApplyNeverHoldsAValue(f *testing.F) {
	f.Add("jira-token-0123456789", "JIRA_TOKEN_VARIABLE", "pass show jira/token")
	f.Add("a token with spaces in it", "TOKEN_ENV_FOR_THE_FUZZ", "secret-tool lookup service x")

	f.Fuzz(func(t *testing.T, token, variable, command string) {
		// Arrange
		token, variable, command = "canary-t-"+token, "CANARY_V_"+variable, "canary-c-"+command
		if len(token) < 16 || !strings.Contains(token+variable+command, "canary") {
			t.Skip("too short to be told apart")
		}

		files := config.Files{Home: written(t, sourcesValued(t, token, variable, command))}

		cfg, _, err := config.LoadLayersAt(files)
		if err != nil {
			t.Skip("not a configuration that loads")
		}

		// Act
		applied, ignored, err := credentials.Apply(cfg, config.CredentialStoreMacOSKeychain)

		// Assert
		shown, _ := json.Marshal(applied)
		said := sentences(ignored, files)

		for _, value := range []string{token, variable, command} {
			if err != nil || strings.Contains(string(shown), value) || strings.Contains(said, value) {
				t.Fatalf("Apply = %v; the configuration or the words hold %q", err, value)
			}
		}
	})
}

func TestASentenceCarriesNoControlByte(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereRepositoryFile, What: "jira.headers.\x1b]52;c;eA==\x07X"}
	files := config.Files{Repo: "/src/\x1b[2Japi/.workflow.json"}

	// Act
	said := source.Sentence(files, anasHome)

	// Assert
	if strings.ContainsFunc(said, unicode.IsControl) {
		t.Errorf("Sentence = %q, want no control character", said)
	}
}

func TestASentenceSaysWhereTheSourceIs(t *testing.T) {
	t.Parallel()

	files := config.Files{Home: anasFile, Repo: apiFile}
	cases := map[credentials.Where]string{
		credentials.WhereHomeFile:       "jira.token in ~/.workflow.json is ignored",
		credentials.WhereRepositoryFile: "jira.token in /src/api/.workflow.json is ignored",
		credentials.WhereEnvironment:    "jira.token in the environment is ignored",
	}

	for where, want := range cases {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			// Arrange
			source := credentials.IgnoredSource{Where: where, What: config.KeyJiraToken}

			// Act
			said := source.Sentence(files, anasHome)

			// Assert
			if !strings.HasPrefix(said, want) || !strings.Contains(said, "keychain alone") {
				t.Errorf("Sentence = %q, want it to begin %q and say the keychain alone is read", said, want)
			}
		})
	}
}

func TestANameSaysWhatAndWhere(t *testing.T) {
	t.Parallel()

	files := config.Files{Home: anasFile, Repo: apiFile}
	cases := map[credentials.Where]string{
		credentials.WhereHomeFile:       "jira.token in ~/.workflow.json",
		credentials.WhereRepositoryFile: "jira.token in /src/api/.workflow.json",
		credentials.WhereEnvironment:    "jira.token in the environment",
	}

	for where, want := range cases {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			// Arrange
			source := credentials.IgnoredSource{Where: where, What: config.KeyJiraToken}

			// Act
			named := source.Named(files, anasHome)

			// Assert
			if named != want {
				t.Errorf("Named = %q, want %q", named, want)
			}
		})
	}
}

func TestAPlaceCarriesNoControlByte(t *testing.T) {
	t.Parallel()

	// Arrange
	source := credentials.IgnoredSource{Where: credentials.WhereRepositoryFile, What: config.KeyJiraToken}
	files := config.Files{Repo: anasHome + "/\x1b]52;c;eA==\x07api/.workflow.json"}

	// Act
	place := source.Place(files, anasHome)

	// Assert
	if want := "~/api/.workflow.json"; place != want {
		t.Errorf("Place = %q, want %q", place, want)
	}
}

func TestShownUnderEachStore(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		store config.CredentialStore
		want  func(config.Config) config.Config
	}{
		"the macOS keychain": {store: config.CredentialStoreMacOSKeychain, want: func(cfg config.Config) config.Config {
			cfg.Jira.Token, cfg.Jira.TokenEnv, cfg.Jira.TokenCommand = "", "", ""

			return cfg
		}},
		"the files": {store: config.CredentialStoreFiles, want: func(cfg config.Config) config.Config { return cfg }},
		"no store looked for": {
			store: config.CredentialStoreUnknown, want: func(config.Config) config.Config { return config.Config{} },
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := layered(t, everySourceHome, `{}`)

			// Act
			shown := credentials.Shown(cfg, tt.store)

			// Assert
			if want := tt.want(cfg); !reflect.DeepEqual(shown, want) {
				t.Errorf("Shown = %+v, want %+v", shown.Redacted().Jira, want.Redacted().Jira)
			}
		})
	}
}

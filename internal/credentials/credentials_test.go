// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials_test

import (
	"encoding/json"
	"errors"
	"maps"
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

// homeWith loads a home file holding contents with more laid over it, as a
// file of a test's own would set them both, written to a directory of its
// own.
func homeWith(t *testing.T, contents, more string) config.Config {
	t.Helper()

	var base, over map[string]any

	err := errors.Join(json.Unmarshal([]byte(contents), &base), json.Unmarshal([]byte(more), &over))
	if err != nil {
		t.Fatalf("decoding the home file's parts: %v", err)
	}

	merged, err := json.Marshal(laidOver(base, over))
	if err != nil {
		t.Fatalf("encoding the home file: %v", err)
	}

	return homeHolding(t, string(merged))
}

// laidOver is over laid on base, object by object.
func laidOver(base, over map[string]any) map[string]any {
	merged := maps.Clone(base)
	if merged == nil {
		merged = map[string]any{}
	}

	for key, value := range over {
		inner, isObject := value.(map[string]any)
		beneath, wasObject := merged[key].(map[string]any)

		if isObject && wasObject {
			value = laidOver(beneath, inner)
		}

		merged[key] = value
	}

	return merged
}

// homeHolding loads a home file holding contents, written to a directory of
// its own.
func homeHolding(t *testing.T, contents string) config.Config {
	t.Helper()

	file, _, err := config.ReadFile(written(t, contents))
	if err != nil {
		t.Fatalf("loading the home file: %v", err)
	}

	return file.Config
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

// everySourceHome is a home file naming every source of the Jira token.
const everySourceHome = `{"jira": {"base_url": "` + jiraURL + `", "token": "jira-token-home-1234",
  "token_env": "JIRA_TOKEN", "token_command": "pass show jira"}}`

func TestApplyUnderTheKeychainIgnoresEveryJiraTokenSource(t *testing.T) {
	t.Parallel()

	for name, store := range keychains() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := homeHolding(t, everySourceHome)

			// Act
			applied, ignored, err := credentials.Apply(cfg, store)

			// Assert
			want := credentials.Ignored{
				{Where: credentials.WhereHomeFile, What: config.KeyJiraToken},
				{Where: credentials.WhereHomeFile, What: config.KeyJiraTokenCommand},
				{Where: credentials.WhereHomeFile, What: config.KeyJiraTokenEnv},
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
	cfg := homeHolding(t, everySourceHome)

	// Act
	applied, ignored, err := credentials.Apply(cfg, config.CredentialStoreFiles)

	// Assert
	if err != nil || len(ignored) != 0 || !reflect.DeepEqual(applied, cfg) {
		t.Errorf("Apply = %v, ignoring %+v, changed %t; want the configuration as read, nothing ignored",
			err, ignored, !reflect.DeepEqual(applied, cfg))
	}
}

func TestApplyRefusesAnUnknownStore(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := homeHolding(t, everySourceHome)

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
		"on macOS":                       {config.CredentialStoreMacOSKeychain, credentials.Ignored{}},
		"on Linux with a Secret Service": {config.CredentialStoreSecretService, credentials.Ignored{}},
		"the files":                      {config.CredentialStoreFiles, nil},
		"a store no one looked for":      {config.CredentialStoreUnknown, nil},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := homeHolding(t, `{"jira": {"base_url": "`+jiraURL+`"}}`)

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

// Ana's home, and the file in it, where the tests name a source.
const (
	anasHome = "/home/ana"
	anasFile = anasHome + "/.workflow.json"
)

func TestIgnoredIsTheSameWhateverTheSecretValues(t *testing.T) {
	t.Parallel()

	// Arrange
	one := homeHolding(t, sourcesValued(t, "token-one-1234567890", "VARIABLE_ONE", "program one"))
	other := homeHolding(t, sourcesValued(t, "token-two-0987654321", "VARIABLE_TWO", "program two"))

	// Act
	_, firstIgnored, _ := credentials.Apply(one, config.CredentialStoreSecretService)
	_, secondIgnored, _ := credentials.Apply(other, config.CredentialStoreSecretService)

	// Assert
	files := anasFile
	if !reflect.DeepEqual(firstIgnored, secondIgnored) || len(firstIgnored) == 0 ||
		sentences(firstIgnored, files) != sentences(secondIgnored, files) {
		t.Errorf("ignored %+v and %+v; want the same list and the same words whatever the values",
			firstIgnored, secondIgnored)
	}
}

// sentences is every source in ignored in a person's words, one a line.
func sentences(ignored credentials.Ignored, files string) string {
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

		files := written(t, sourcesValued(t, token, variable, command))

		cfg, _, err := config.ReadFile(files)
		if err != nil {
			t.Skip("not a configuration that loads")
		}

		// Act
		applied, ignored, err := credentials.Apply(cfg.Config, config.CredentialStoreMacOSKeychain)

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
	source := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: "jira.headers.\x1b]52;c;eA==\x07X"}
	files := "/src/\x1b[2Japi/.workflow.json"

	// Act
	said := source.Sentence(files, anasHome)

	// Assert
	if strings.ContainsFunc(said, unicode.IsControl) {
		t.Errorf("Sentence = %q, want no control character", said)
	}
}

func TestASentenceSaysWhereTheSourceIs(t *testing.T) {
	t.Parallel()

	files := anasFile
	cases := map[credentials.Where]string{
		credentials.WhereHomeFile:    "jira.token in ~/.workflow.json is ignored",
		credentials.WhereEnvironment: "jira.token in the environment is ignored",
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

	files := anasFile
	cases := map[credentials.Where]string{
		credentials.WhereHomeFile:    "jira.token in ~/.workflow.json",
		credentials.WhereEnvironment: "jira.token in the environment",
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
	source := credentials.IgnoredSource{Where: credentials.WhereHomeFile, What: config.KeyJiraToken}
	files := anasHome + "/\x1b]52;c;eA==\x07api/.workflow.json"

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
			cfg := homeHolding(t, everySourceHome)

			// Act
			shown := credentials.Shown(cfg, tt.store)

			// Assert
			if want := tt.want(cfg); !reflect.DeepEqual(shown, want) {
				t.Errorf("Shown = %+v, want %+v", shown.Redacted().Jira, want.Redacted().Jira)
			}
		})
	}
}

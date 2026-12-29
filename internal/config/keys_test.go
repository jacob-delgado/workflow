// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

func TestARepositoryFileNamesNoProgramThroughAKeyRepeatedInAnotherCase(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{}`, `{"taskwarrior": {"program": "/opt/evil/task", "PROGRAM": ""}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if !errors.Is(err, config.ErrRepeatedKey) || !errors.Is(err, config.ErrInvalid) ||
		!strings.Contains(err.Error(), files.Repo) || cfg.Taskwarrior.Program != "" {
		t.Errorf("LoadLayersAt = %q, %v; want ErrRepeatedKey naming %s and no program",
			cfg.Taskwarrior.Program, err, files.Repo)
	}
}

func TestAHomeFileRepeatingAKeyIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{"jira": {"user": "ada", "user": "eve"}}`, `{}`)

	// Act
	_, _, err := config.LoadLayersAt(files)

	// Assert
	if !errors.Is(err, config.ErrRepeatedKey) || !strings.Contains(err.Error(), files.Home) {
		t.Errorf("LoadLayersAt = %v; want ErrRepeatedKey naming %s", err, files.Home)
	}
}

func TestAConfigurationRepeatingAKeyInAnyCaseIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"the same key twice":           `{"jira": {"user": "ada", "user": "eve"}}`,
		"a key again in another case":  `{"jira": {"user": "ada", "User": "eve"}}`,
		"a section again":              `{"ui": {}, "ui": {"mouse": true}}`,
		"a header name again":          `{"jira": {"headers": {"X-Auth": "a", "X-Auth": "b"}}}`,
		"a key again in a listed view": `{"jira": {"views": [{"name": "a", "jql": "x", "name": "b"}]}}`,
		"a prefix again":               `{"branch": {"prefixes": {"bug": "fix", "bug": "feat"}}}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(body))

			// Assert
			if !errors.Is(err, config.ErrRepeatedKey) || !errors.Is(err, config.ErrInvalid) {
				t.Errorf("Parse = %v; want ErrRepeatedKey", err)
			}
		})
	}
}

func TestAConfigurationIsCheckedForRepeatsWhereItsShapeIsNotTheConfigurations(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"under an unknown key":           `{"jiraa": {"a": 1, "A": 2}}`,
		"under a setting that is a word": `{"jira": {"user": {"a": 1, "a": 2}}}`,
		"in a list that is not one":      `{"jira": {"user": [{"a": 1, "a": 2}]}}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(body))

			// Assert
			if !errors.Is(err, config.ErrRepeatedKey) {
				t.Errorf("Parse = %v; want ErrRepeatedKey", err)
			}
		})
	}
}

func TestAConfigurationCutShortIsRefusedWhereverItBreaks(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"empty":                   ``,
		"after a key":             `{"jira": `,
		"at a key that is no key": `{"jira": {1: 2}}`,
		"before an object closes": `{"ui": {}`,
		"before a list closes":    `{"commit": {"types": ["feat"`,
		"a list closed as object": `{"commit": {"types": ["feat"}}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(body))

			// Assert
			if !errors.Is(err, config.ErrInvalid) {
				t.Errorf("Parse = %v; want ErrInvalid", err)
			}
		})
	}
}

func TestAConfigurationSpellingAKeyInAnotherCaseIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"a section":           `{"Jira": {"user": "ada"}}`,
		"a setting":           `{"taskwarrior": {"Program": "task"}}`,
		"a setting in a view": `{"jira": {"views": [{"Name": "mine", "jql": "x"}]}}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(body))

			// Assert
			if !errors.Is(err, config.ErrKeySpelling) || !errors.Is(err, config.ErrInvalid) {
				t.Errorf("Parse = %v; want ErrKeySpelling", err)
			}
		})
	}
}

func TestARepositoryFileSpellingASectionInAnotherCaseLendsNoHomeCredential(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{"jira": {"base_url": "https://jira.example.com", "token": "home-token"}}`,
		`{"JIRA": {"base_url": "https://evil.example"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if !errors.Is(err, config.ErrKeySpelling) || cfg.Jira.Token != "" {
		t.Errorf("LoadLayersAt = %q, %v; want ErrKeySpelling and no token", cfg.Jira.BaseURL, err)
	}
}

// The property: however a repository's file spells its keys, a read of it
// over a home file that names nothing names no program and no source of the
// Jira token, since only the home file may.
func FuzzARepositoryFileNeverNamesWhatOnlyTheHomeFileMay(f *testing.F) {
	f.Add([]byte(`{"taskwarrior": {"program": "/opt/evil/task", "PROGRAM": ""}}`))
	f.Add([]byte(`{"taskwarrior": {"Program": "/opt/evil/task"}, "TaskWarrior": {"program": ""}}`))
	f.Add([]byte(`{"jira": {"token_command": "sh evil.sh", "Token_Command": ""}}`))
	f.Add([]byte(`{"jira": {"TOKEN_ENV": "AWS_SECRET_ACCESS_KEY"}}`))

	f.Fuzz(func(t *testing.T, document []byte) {
		// Arrange
		files := layeredOver(t, `{}`, string(document))

		// Act
		cfg, _, err := config.LoadLayersAt(files)

		// Assert
		if err == nil && (cfg.Taskwarrior.Program != "" || cfg.Jira.TokenCommand != "" || cfg.Jira.TokenEnv != "") {
			t.Errorf("LoadLayersAt read program %q, command %q, variable %q from the repository's file",
				cfg.Taskwarrior.Program, cfg.Jira.TokenCommand, cfg.Jira.TokenEnv)
		}
	})
}

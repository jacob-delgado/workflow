// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/jacob-delgado/workflow/internal/config"
)

func TestLoadReadsTheHomeFile(t *testing.T) {
	t.Parallel()

	// Arrange
	homeDir := t.TempDir()
	wantPath := write(t, homeDir, completeConfig)

	// Act
	cfg, err := config.Load(homeDir, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Assert
	if cfg.Path != wantPath {
		t.Errorf("loaded %s, want %s", cfg.Path, wantPath)
	}

	if cfg.Messaging.Channel != devChannel {
		t.Errorf("messaging.channel = %q, want #dev", cfg.Messaging.Channel)
	}
}

func TestLoadReportsNotFound(t *testing.T) {
	t.Parallel()

	// Act
	_, err := config.Load(t.TempDir(), "")

	// Assert
	if !errors.Is(err, config.ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestLoadRejectsMalformedAndUnknownKeys(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"malformed JSON": `{"jira": `,
		// A misspelled key that loaded silently would look exactly like a
		// credential the user never set.
		"unknown key": `{"jiraa": {"token": "x"}}`,
		"unknown nested key": `{"jira": {"base_url": "https://jira.example.com",` +
			` "tokenn": "x"}}`,
		"a request timeout that is not a duration": `{"timing": {"request_timeout": "fast"}}`,
		"a CI interval that is not positive":       `{"timing": {"ci_interval": "0s"}}`,
	}

	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			workDir := t.TempDir()
			write(t, workDir, contents)

			// Act
			_, err := config.Load(workDir, "")

			// Assert
			if !errors.Is(err, config.ErrInvalid) {
				t.Errorf("error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestALoadReadsTheConfigurationWithItsRevision(t *testing.T) {
	t.Parallel()

	// Arrange
	path := write(t, t.TempDir(), readContents)

	// Act
	cfg, revision, err := config.ReadFile(path)
	// Assert
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	if cfg.Jira.BaseURL != "https://read.example.com" || cfg.Path != path {
		t.Errorf("ReadFile = Jira at %q from %q, want the file's configuration from %q", cfg.Jira.BaseURL, cfg.Path, path)
	}

	if want := revisionOf(t, path); revision != want || !revision.Exists() {
		t.Errorf("ReadFile revision = %v, want the file's, %v", revision, want)
	}
}

func TestALoadOfNoFileIsTheDefaultsAtNoFile(t *testing.T) {
	t.Parallel()

	cases := map[string]func(dir string) string{
		"a missing file": func(dir string) string { return filepath.Join(dir, config.FileName) },
		"an empty path":  func(string) string { return "" },
	}

	for name, pathIn := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := pathIn(t.TempDir())
			want := config.File{Config: config.Default()}
			want.Path = files

			// Act
			cfg, revision, err := config.ReadFile(files)

			// Assert
			if err != nil || revision != (config.Revision{}) || !reflect.DeepEqual(cfg, want) {
				t.Errorf("ReadFile = %+v at %v, %v; want the defaults at the no-file revision", cfg, revision, err)
			}
		})
	}
}

func TestALoadRefusesAFileThatIsNotValid(t *testing.T) {
	t.Parallel()

	// Arrange
	path := write(t, t.TempDir(), `{"jira": `)

	// Act
	_, _, err := config.ReadFile(path)

	// Assert
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("ReadFile = %v, want ErrInvalid", err)
	}
}

func TestALoadReportsAFileItCannotRead(t *testing.T) {
	t.Parallel()

	// Act
	_, _, err := config.ReadFile(t.TempDir())

	// Assert
	if err == nil || errors.Is(err, os.ErrNotExist) || errors.Is(err, config.ErrInvalid) {
		t.Errorf("ReadFile a directory = %v, want the read's own failure", err)
	}
}

func TestALoadReportsAFileItCannotOpen(t *testing.T) {
	t.Parallel()

	// Arrange
	// A regular file where the home directory should be: no file can be
	// opened inside a file, whoever asks, and that is no missing file.
	notADirectory := write(t, t.TempDir(), "{}")
	path := filepath.Join(notADirectory, config.FileName)

	// Act
	_, _, err := config.ReadFile(path)

	// Assert
	if !errors.Is(err, syscall.ENOTDIR) || !strings.Contains(err.Error(), path) {
		t.Errorf("ReadFile = %v, want the open's own failure, naming %s", err, path)
	}
}

func TestParseAcceptsAValidConfig(t *testing.T) {
	t.Parallel()

	// Act
	cfg, err := config.Parse(strings.NewReader(`{"jira": {"base_url": "https://jira.example.com"}}`))
	// Assert
	if err != nil {
		t.Fatalf("Parse returned %v, want nil", err)
	}

	if cfg.Jira.BaseURL != "https://jira.example.com" {
		t.Errorf("jira.base_url = %q, want the parsed value", cfg.Jira.BaseURL)
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"an unknown key":        `{"jiraa": {"token": "x"}}`,
		"a bad request timeout": `{"timing": {"request_timeout": "soon"}}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(body))

			// Assert
			if !errors.Is(err, config.ErrInvalid) {
				t.Errorf("error = %v, want ErrInvalid", err)
			}
		})
	}
}

// errReadFailed is the failure of a reader that cannot be read.
var errReadFailed = errors.New("the read failed")

func TestParseReportsAReaderThatFails(t *testing.T) {
	t.Parallel()

	// Act
	_, err := config.Parse(iotest.ErrReader(errReadFailed))

	// Assert
	if !errors.Is(err, config.ErrInvalid) || !errors.Is(err, errReadFailed) {
		t.Errorf("Parse = %v, want ErrInvalid wrapping the read's own failure", err)
	}
}

func TestParseRefusesAnAddressOrAForgeItCannotUse(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		body string
		want error
	}{
		"a base URL with a login": {
			body: `{"jira": {"base_url": "https://u:p@jira.example.com"}}`, want: config.ErrCredentialInBaseURL,
		},
		"a base URL that is no address": {
			body: `{"jira": {"base_url": "jira.example.com"}}`, want: config.ErrInvalidBaseURL,
		},
		"a forge kind naming no forge": {body: `{"forge": {"kind": "gitlub"}}`, want: config.ErrUnknownForgeKind},
		"a forge kind in capitals":     {body: `{"forge": {"kind": "GitHub"}}`, want: config.ErrUnknownForgeKind},
		"a forge kind spaced out":      {body: `{"forge": {"kind": " gitlab "}}`, want: config.ErrUnknownForgeKind},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(tt.body))

			// Assert
			if !errors.Is(err, config.ErrInvalid) || !errors.Is(err, tt.want) {
				t.Errorf("Parse = %v, want ErrInvalid wrapping %v", err, tt.want)
			}
		})
	}
}

// forgeGitHub is GitHub as forge.kind spells it.
const forgeGitHub = "github"

func TestParseTakesEitherForgeByName(t *testing.T) {
	t.Parallel()

	// Spelled as the API's contract spells them, and no other way.
	for _, kind := range []string{"", forgeGitHub, "gitlab"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			// Act
			cfg, err := config.Parse(strings.NewReader(`{"forge": {"kind": "` + kind + `", "host": "git.example.com"}}`))

			// Assert
			if err != nil || cfg.Forge.Kind != kind {
				t.Errorf("Parse = forge.kind %q, %v; want %q read", cfg.Forge.Kind, err, kind)
			}
		})
	}
}

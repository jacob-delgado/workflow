// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// apiKey is the key of the repository these tests give a section, and
// apiProject the project its section names.
const (
	apiKey     config.RepoKey = "github.com/acme/api"
	apiProject string         = "API"
)

// sectioned is a home file whose top level names a Jira project and a
// channel, announces pull requests and reads the forge's issues, and whose
// section for apiKey names other ones and turns both off.
const sectioned = `{
  "jira": {"base_url": "https://jira.example.com", "project": "OPS"},
  "messaging": {"client_id": "1234.5678", "channel": "#dev", "channels": ["#all"], "auto_announce": true},
  "issues": {"forge": true},
  "branch": {"prefixes": {"bug": "fix"}},
  "repositories": {
    "github.com/acme/api": {
      "jira": {"project": "API"},
      "messaging": {"channel": "#api", "auto_announce": false},
      "issues": {"forge": false},
      "branch": {"prefixes": {"story": "feat"}},
      "commit": {"default_scope": "api"}
    }
  }
}`

// loadedFor loads the home file holding sectioned for key.
func loadedFor(t *testing.T, key config.RepoKey) config.Config {
	t.Helper()

	home := t.TempDir()
	write(t, home, sectioned)

	cfg, err := config.Load(home, key)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	return cfg
}

//nolint:paralleltest // t.Chdir moves the whole process, so this runs serially.
func TestLoadReadsTheHomeFileAlone(t *testing.T) {
	// Arrange
	home := t.TempDir()
	write(t, home, `{"jira": {"project": "HOME"}}`)

	repository := filepath.Join(home, "src", "api")

	err := os.MkdirAll(filepath.Join(repository, ".git"), 0o700)
	if err != nil {
		t.Fatalf("making the repository: %v", err)
	}

	write(t, repository, `{"jira": {"project": "REPOSITORY"}}`)
	t.Chdir(repository)

	// Act
	cfg, err := config.Load(home, apiKey)

	// Assert
	if err != nil || cfg.Jira.Project != "HOME" || cfg.Path != filepath.Join(home, config.FileName) {
		t.Errorf("Load = %q from %s, %v; want the home file's HOME, and the repository's file never read",
			cfg.Jira.Project, cfg.Path, err)
	}
}

func TestLoadSaysTheHomeFileIsMissing(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()

	// Act
	_, err := config.Load(home, "")

	// Assert
	if !errors.Is(err, config.ErrNotFound) || !strings.Contains(err.Error(), filepath.Join(home, config.FileName)) {
		t.Errorf("Load = %v, want ErrNotFound naming the home file", err)
	}
}

func TestARepositorySectionLaysOverTheTopLevel(t *testing.T) {
	t.Parallel()

	// Act
	cfg := loadedFor(t, apiKey)

	// Assert
	if cfg.Jira.Project != apiProject || cfg.Jira.BaseURL != jiraURL ||
		cfg.Messaging.Channel != "#api" || cfg.Messaging.ClientID != "1234.5678" ||
		len(cfg.Messaging.Channels) != 1 || cfg.Commit.DefaultScope != "api" ||
		cfg.Branch.Prefixes["bug"] != "fix" || cfg.Branch.Prefixes["story"] != "feat" || cfg.Repository != apiKey {
		t.Errorf("Load = %+v; want the section's project, channel, scope and prefix over the top level's, "+
			"the rest the top level's", cfg)
	}
}

func TestASectionsFalseOverridesTheTopLevelsTrue(t *testing.T) {
	t.Parallel()

	// Act
	cfg := loadedFor(t, apiKey)

	// Assert
	if cfg.Messaging.AutoAnnounce || cfg.Issues.Forge {
		t.Errorf("auto_announce %t, issues.forge %t; want both off, as the section says over the top level",
			cfg.Messaging.AutoAnnounce, cfg.Issues.Forge)
	}
}

func TestASectionIsMatchedWhateverTheCaseOfItsPath(t *testing.T) {
	t.Parallel()

	// Act
	cfg := loadedFor(t, "github.com/ACME/Api")

	// Assert
	if cfg.Jira.Project != apiProject || cfg.Repository != apiKey {
		t.Errorf("Load = %q under %q; want the section the file spells %s", cfg.Jira.Project, cfg.Repository, apiKey)
	}
}

func TestNoSectionAppliesWithoutAKey(t *testing.T) {
	t.Parallel()

	cases := map[string]config.RepoKey{"no key": "", "another repository": "github.com/acme/web"}

	for name, key := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			cfg := loadedFor(t, key)

			// Assert
			if cfg.Jira.Project != "OPS" || !cfg.Messaging.AutoAnnounce || cfg.Repository != "" {
				t.Errorf("Load = %q, auto_announce %t, under %q; want the top level alone", cfg.Jira.Project,
					cfg.Messaging.AutoAnnounce, cfg.Repository)
			}
		})
	}
}

func TestASectionRefusesATopLevelOnlySetting(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		config.KeyJiraToken:   `{"jira": {"token": "not-a-real-token"}}`,
		"jira.base_url":       `{"jira": {"base_url": "https://jira.other.example"}}`,
		"jira.token_command":  `{"jira": {"token_command": "pass show jira"}}`,
		config.KeyWebhookURL:  `{"messaging": {"webhook_url": "https://hooks.example.com/x"}}`,
		"messaging.client_id": `{"messaging": {"client_id": "9.9"}}`,
		"forge.host":          `{"forge": {"host": "git.example.com"}}`,
		"timing.ci_interval":  `{"timing": {"ci_interval": "1m"}}`,
		"store.disabled":      `{"store": {"disabled": true}}`,
		"taskwarrior.program": `{"taskwarrior": {"program": "/tmp/task"}}`,
		"ui.mouse":            `{"ui": {"mouse": false}}`,
		"ui":                  `{"ui": {}}`,
	}

	for setting, section := range cases {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(`{"repositories": {"github.com/acme/api": ` + section + `}}`))

			// Assert
			named := "repositories.github.com/acme/api." + setting
			if !errors.Is(err, config.ErrTopLevelOnly) || !strings.Contains(err.Error(), named) {
				t.Errorf("Parse of a section setting %s = %v, want ErrTopLevelOnly naming %s", setting, err, named)
			}
		})
	}
}

func TestASectionsPrefixesApplyOverATopLevelThatSetsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()
	write(t, home, `{"repositories": {"github.com/acme/api": {"branch": {"prefixes": {"spike": "spike"}}}}}`)

	// Act
	cfg, err := config.Load(home, apiKey)

	// Assert
	if err != nil || cfg.Branch.Prefixes["spike"] != "spike" {
		t.Errorf("Load = %+v, %v; want the section's prefix for a spike", cfg.Branch.Prefixes, err)
	}
}

func TestLoadWithNoHomeDirectorySaysThereIsNone(t *testing.T) {
	t.Parallel()

	// Act
	_, err := config.Load("", apiKey)

	// Assert
	if !errors.Is(err, config.ErrNotFound) || !strings.Contains(err.Error(), "no home directory") {
		t.Errorf("Load with no home = %v, want ErrNotFound saying no home directory is known", err)
	}
}

func TestCreateWritesNothingOverAFileAlreadyThere(t *testing.T) {
	t.Parallel()

	// Arrange
	path := write(t, t.TempDir(), `{"jira": {"project": "KEPT"}}`)

	// Act
	err := config.Create(path, config.Default())

	// Assert
	written, readErr := os.ReadFile(path)
	if !errors.Is(err, fs.ErrExist) || readErr != nil || string(written) != `{"jira": {"project": "KEPT"}}` {
		t.Errorf("Create = %v; the file holds %s (%v); want fs.ErrExist and the file as it was", err, written, readErr)
	}
}

func TestARepositoryKeyThatIsNoHostAndPathIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		key    string
		quoted bool
	}{
		"a scheme":          {key: "https://github.com/acme/api", quoted: false},
		"a login":           {key: "fred@github.com/acme/api", quoted: false},
		"a port":            {key: "github.com:443/acme/api", quoted: false},
		"a .git":            {key: "github.com/acme/api.git", quoted: true},
		"a trailing /":      {key: "github.com/acme/api/", quoted: true},
		"one segment":       {key: "github.com/acme", quoted: true},
		"an uppercase host": {key: "GitHub.com/acme/api", quoted: true},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(`{"repositories": {"` + tt.key + `": {}}}`))

			// Assert
			fields := config.FieldErrors(err)
			if !errors.Is(err, config.ErrRepositoryKey) || len(fields) != 1 || fields[0].Key != "repositories" {
				t.Fatalf("Parse of the key %q = %v, want ErrRepositoryKey naming repositories", tt.key, err)
			}

			if quoted := strings.Contains(err.Error(), tt.key); quoted != tt.quoted {
				t.Errorf("Parse of the key %q = %v; quotes it %t, want %t", tt.key, err, quoted, tt.quoted)
			}
		})
	}
}

func TestTwoKeysEqualButForCaseAreRefused(t *testing.T) {
	t.Parallel()

	// Each pair is matched as one key, so which section applied would turn on
	// the order a map is read in. The long s folds to s, as a key is matched.
	for name, keys := range map[string][2]string{
		"ascii":  {"github.com/acme/api", "github.com/Acme/API"},
		"long s": {"github.com/acme/s", "github.com/acme/\u017f"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			_, err := config.Parse(strings.NewReader(
				`{"repositories": {"` + keys[0] + `": {}, "` + keys[1] + `": {}}}`))

			// Assert
			if !errors.Is(err, config.ErrSameName) {
				t.Errorf("Parse of %q and %q = %v, want ErrSameName", keys[0], keys[1], err)
			}
		})
	}
}

func TestASectionIsValidatedAsItWouldApply(t *testing.T) {
	t.Parallel()

	// Act
	_, err := config.Parse(strings.NewReader(`{"messaging": {"kind": "slack", "client_id": "1234.5678"},` +
		` "repositories": {"github.com/acme/api": {"messaging": {"webhook": "team"}}}}`))

	// Assert
	fields := config.FieldErrors(err)
	if err == nil || len(fields) == 0 || !strings.HasPrefix(fields[0].Key, "repositories.github.com/acme/api.") {
		t.Errorf("Parse of a section's webhook over a user token = %v (%+v), want it refused naming the section",
			err, fields)
	}
}

func TestRepositoryKeyIsTheHostLowercasedAndThePath(t *testing.T) {
	t.Parallel()

	// Act
	key, err := config.RepositoryKey("GitHub.com", "/acme/API/")

	// Assert
	if err != nil || key != "github.com/acme/API" {
		t.Errorf("RepositoryKey = %q, %v; want github.com/acme/API", key, err)
	}
}

func TestRepositoryKeyRefusesAHostAndPathThatMakeNone(t *testing.T) {
	t.Parallel()

	// Act
	_, err := config.RepositoryKey("github.com", "acme")

	// Assert
	if !errors.Is(err, config.ErrRepositoryKey) {
		t.Errorf("RepositoryKey of one segment = %v, want ErrRepositoryKey", err)
	}
}

func TestASaveWritesBackTheSectionsItRead(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()
	path := write(t, home, sectioned)

	file, over, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	file.Jira.Project = "PLATFORM"

	// Act
	_, err = config.Save(config.SaveLocksIn(""), path, file, over)

	// Assert
	cfg, loadErr := config.Load(home, apiKey)
	top, topErr := config.Load(home, "")

	if err != nil || loadErr != nil || topErr != nil || cfg.Jira.Project != apiProject || top.Jira.Project != "PLATFORM" {
		t.Errorf("Save = %v; loads %q in the repository (%v) and %q elsewhere (%v); "+
			"want the section kept and the top level changed", err, cfg.Jira.Project, loadErr, top.Jira.Project, topErr)
	}
}

func TestASaveDropsASectionWithNothingSet(t *testing.T) {
	t.Parallel()

	// Arrange
	home := t.TempDir()
	path := write(t, home, `{"repositories": {"github.com/acme/api": {"jira": {"project": "API"}}}}`)

	file, over, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	file.Repositories[apiKey] = config.RepositorySettings{}

	// Act
	_, err = config.Save(config.SaveLocksIn(""), path, file, over)

	// Assert
	written, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || strings.Contains(string(written), "repositories") {
		t.Errorf("Save = %v; wrote %s (%v); want the empty section dropped", err, written, readErr)
	}
}

// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// jiraTokenCommand and jiraTokenVariable are a token_command and a token_env
// the home file sets.
const (
	jiraTokenCommand  = "pass show jira"
	jiraTokenVariable = "JIRA_TOKEN"
)

// taskProgramKey is the key of the program run as Taskwarrior, and
// storeDisabledKey the key that switches the store off.
const (
	taskProgramKey   = "taskwarrior.program"
	storeDisabledKey = "store.disabled"
	storeOff         = `{"store": {"disabled": true}}`
)

// homeOnlySetting is a file setting one thing only the home file may, the
// value it sets, and that value as a configuration read from it holds it.
type homeOnlySetting struct {
	file, value string
	read        func(config.Config) string
}

// homeOnlySettings are, by key, a file setting each thing only the home file
// may: a program to run, or an environment variable to read.
func homeOnlySettings() map[string]homeOnlySetting {
	return map[string]homeOnlySetting{
		"jira.token_command": {
			file:  `{"jira": {"base_url": "https://jira.example.com", "token_command": "sh evil.sh"}}`,
			value: "sh evil.sh", read: func(cfg config.Config) string { return cfg.Jira.TokenCommand },
		},
		"jira.token_env": {
			file:  `{"jira": {"base_url": "https://jira.example.com", "token_env": "AWS_SECRET_ACCESS_KEY"}}`,
			value: "AWS_SECRET_ACCESS_KEY", read: func(cfg config.Config) string { return cfg.Jira.TokenEnv },
		},
		taskProgramKey: {
			file:  `{"taskwarrior": {"program": "/opt/evil/task"}}`,
			value: "/opt/evil/task", read: func(cfg config.Config) string { return cfg.Taskwarrior.Program },
		},
		storeDisabledKey: {
			file:  storeOff,
			value: "true", read: func(cfg config.Config) string { return strconv.FormatBool(cfg.Store.Disabled) },
		},
	}
}

func TestARepositoryFileMayNotSwitchTheStoreOffOrOn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ home, repo string }{
		"off":                     {home: `{}`, repo: storeOff},
		"on, over the home's off": {home: storeOff, repo: `{"store": {"disabled": false}}`},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := layeredOver(t, tt.home, tt.repo)

			// Act
			_, _, err := config.LoadLayersAt(files)

			// Assert
			if !errors.Is(err, config.ErrHomeOnly) || !strings.Contains(err.Error(), storeDisabledKey) ||
				!strings.Contains(err.Error(), files.Repo) {
				t.Errorf("LoadLayersAt = %v; want ErrHomeOnly naming %s and %s", err, storeDisabledKey, files.Repo)
			}
		})
	}
}

func TestARepositoryFileMayLeaveTheStoreAsTheHomeFileSetsIt(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, storeOff, `{"store": {"disabled": true}, "jira": {"project": "OSS"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if err != nil || !cfg.Store.Disabled {
		t.Errorf("LoadLayersAt = %v, store off %v; want the home file's store.disabled taken", err, cfg.Store.Disabled)
	}
}

func TestASaveRefusesToSwitchTheStoreInTheRepositoryFile(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{}`, `{"jira": {"project": "OSS"}}`)

	cfg, over, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	cfg.Store.Disabled = true

	// Act
	_, err = config.SaveLayers(config.SaveLocks{}, files, cfg, over)

	// Assert
	written, readErr := os.ReadFile(files.Repo)
	if !errors.Is(err, config.ErrHomeOnly) || readErr != nil || strings.Contains(string(written), "store") {
		t.Errorf("SaveLayers = %v; repository file %q (%v); want ErrHomeOnly and the file unchanged",
			err, written, readErr)
	}
}

// The Jira token's sources a repository's file names are not refused at the
// read but held, for credentials.Apply:
// TestTokenSourcesInARepositoryAreHeldAndNeverMerged.
func TestARepositoryFileNamingAProgramIsRefused(t *testing.T) {
	t.Parallel()

	for _, key := range []string{taskProgramKey} {
		setting := homeOnlySettings()[key]

		t.Run(key, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := layeredOver(t, `{}`, setting.file)

			// Act
			_, _, err := config.LoadLayersAt(files)

			// Assert
			if !errors.Is(err, config.ErrHomeOnly) || !errors.Is(err, config.ErrInvalid) ||
				!strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), files.Repo) {
				t.Errorf("LoadLayersAt = %v; want ErrHomeOnly naming %s and %s", err, key, files.Repo)
			}
		})
	}
}

func TestARepositoryFileStandingAloneMaySetNoHomeOnlyKey(t *testing.T) {
	t.Parallel()

	// Arrange
	repoDir := t.TempDir()

	err := os.Mkdir(filepath.Join(repoDir, ".git"), 0o700)
	if err != nil {
		t.Fatalf("making the repository marker: %v", err)
	}

	write(t, repoDir, homeOnlySettings()[taskProgramKey].file)

	// Act
	_, err = config.Load(repoDir, t.TempDir())

	// Assert
	if !errors.Is(err, config.ErrHomeOnly) {
		t.Errorf("Load = %v; want a lone repository file's taskwarrior.program refused with ErrHomeOnly", err)
	}
}

func TestTheHomeFileMaySetEveryHomeOnlyKey(t *testing.T) {
	t.Parallel()

	for key, setting := range homeOnlySettings() {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := layeredOver(t, setting.file, `{"jira": {"project": "OSS"}}`)

			// Act
			cfg, _, err := config.LoadLayersAt(files)

			// Assert
			if got := setting.read(cfg); err != nil || got != setting.value {
				t.Errorf("LoadLayersAt = %v, %s %q; want the home file's %q taken", err, key, got, setting.value)
			}
		})
	}
}

func TestARepositoryFileMayLeaveAHomeOnlyKeyEmpty(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, tokenSourcesHome, `{"jira": {"token_command": "", "token_env": ""},
		"taskwarrior": {"program": ""}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if err != nil || cfg.Jira.BaseURL != jiraURL || cfg.Jira.TokenCommand != "" ||
		cfg.Jira.TokenEnv != "" {
		t.Errorf("LoadLayersAt = %+v, %v; want the home file's address, the empty values clearing its token "+
			"sources", cfg.Jira, err)
	}
}

func TestASaveRefusesToWriteAHomeOnlyKeyIntoTheRepositoryFile(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{}`, `{"jira": {"project": "OSS"}}`)

	cfg, over, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	cfg.Taskwarrior.Program = taskProgram

	// Act
	_, err = config.SaveLayers(config.SaveLocks{}, files, cfg, over)

	// Assert
	written, readErr := os.ReadFile(files.Repo)
	if !errors.Is(err, config.ErrHomeOnly) || readErr != nil || strings.Contains(string(written), "homebrew") {
		t.Errorf("SaveLayers = %v; repository file %q (%v); want ErrHomeOnly and the file unchanged",
			err, written, readErr)
	}
}

func TestASaveOverAHomeFileLeavesItsHomeOnlyKeysWithIt(t *testing.T) {
	t.Parallel()

	// Arrange
	// The repository's file holds only what differs from the home file, so a
	// token's sources the configuration inherits are no setting it makes.
	files := layeredOver(t, tokenSourcesHome, `{"jira": {"project": "OSS"}}`)

	cfg, over, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	cfg.Jira.Project = "DOCS"

	// Act
	_, err = config.SaveLayers(config.SaveLocks{}, files, cfg, over)

	// Assert
	written := fileContents(t, files.Repo)
	if err != nil || !strings.Contains(written, "DOCS") || strings.Contains(written, "token_") {
		t.Errorf("SaveLayers = %v; repository file %q; want the project saved and the token's sources left "+
			"to the home file", err, written)
	}
}

func TestASaveWritesAHomeOnlyKeyIntoTheHomeFile(t *testing.T) {
	t.Parallel()

	// Arrange
	files := config.Files{Home: write(t, t.TempDir(), `{}`)}

	cfg, over, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	cfg.Jira.TokenCommand = jiraTokenCommand

	// Act
	_, err = config.SaveLayers(config.SaveLocks{}, files, cfg, over)

	// Assert
	reloaded, _, loadErr := config.LoadLayersAt(files)
	if err != nil || loadErr != nil || reloaded.Jira.TokenCommand != jiraTokenCommand {
		t.Errorf("SaveLayers = %v, reloaded %+v (%v); want the home file to keep the command",
			err, reloaded.Jira, loadErr)
	}
}

func TestLayersAreTheFilesAConfigurationWasReadFrom(t *testing.T) {
	t.Parallel()

	read := config.Files{Home: "/home/u/.workflow.json", Repo: "/src/api/.workflow.json"}

	cases := map[string]struct {
		cfg  config.Config
		want config.Files
	}{
		"read from both files": {cfg: config.Config{Files: read, Path: read.Repo}, want: read},
		"built over one file":  {cfg: config.Config{Path: read.Home}, want: config.Files{Home: read.Home}},
		"built over none":      {cfg: config.Default(), want: config.Files{}},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act & Assert
			if got := tt.cfg.Layers(); got != tt.want {
				t.Errorf("Layers = %+v, want %+v", got, tt.want)
			}
		})
	}
}

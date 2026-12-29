// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/jacob-delgado/workflow/internal/config"
)

// channelKey is the key of the channel a user token posts to.
const channelKey = "messaging.channel"

func TestARepositoryFileHoldingATerminalControlIsRefusedNamingTheSetting(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ file, key string }{
		"a channel that writes the clipboard": {
			file: `{"messaging": {"client_id": "x", "channel": "\u001b]52;c;ZWNobyBoaQ==\u0007#team"}}`,
			key:  channelKey,
		},
		"a branch template that sets the title": {
			file: `{"branch": {"template": "\u001b]0;title\u0007{key}"}}`, key: "branch.template",
		},
		"a view name that clears the screen": {
			file: `{"jira": {"views": [{"name": "\u009b2Jmine", "jql": "x"}]}}`, key: "jira.views[0].name",
		},
		"a header name that is an escape": {
			file: `{"jira": {"headers": {"\u001b]52;c;x\u0007": "value"}}}`, key: "jira.headers",
		},
		"a webhook name that erases a line": {
			file: `{"messaging": {"webhook": "team\u001b[2K"}}`, key: "messaging.webhook",
		},
		"a program with a carriage return": {file: `{"taskwarrior": {"program": "a\rb"}}`, key: taskProgramKey},
		"a program with a NUL":             {file: `{"taskwarrior": {"program": "a\u0000b"}}`, key: taskProgramKey},
		"a key that is an escape":          {file: `{"jira": {"\u001b[2K": 1}}`, key: "jira"},
		"a value deep in arrays the configuration does not read": {
			file: `{"jira": {"base_url": [["\u001b[2K"]]}}`, key: "jira.base_url[0][0]",
		},
		"a value at the top level": {file: `"\u0007"`, key: "the top level"},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files := layeredOver(t, `{}`, testCase.file)

			// Act
			_, _, err := config.LoadLayersAt(files)

			// Assert
			refused := slices.ContainsFunc(config.FieldErrors(err), func(field config.FieldError) bool {
				return field.Key == testCase.key
			})
			if !errors.Is(err, config.ErrControlCharacter) || !errors.Is(err, config.ErrInvalid) || !refused ||
				!strings.Contains(err.Error(), testCase.key) || strings.ContainsFunc(err.Error(), unicode.IsControl) {
				t.Errorf("LoadLayersAt = %q; want ErrControlCharacter refusing %s, with no control character",
					err, testCase.key)
			}
		})
	}
}

func TestTextMayHoldALineFeedAndATab(t *testing.T) {
	t.Parallel()

	// Act
	cfg, err := config.Parse(strings.NewReader(`{"messaging": {"announcement": "{key}\n\t{summary}"}}`))

	// Assert
	if err != nil || cfg.Messaging.Announcement != "{key}\n\t{summary}" {
		t.Errorf("Parse = %q, %v; want the line feed and the tab kept", cfg.Messaging.Announcement, err)
	}
}

// controlledChannel is a channel holding an escape that erases a line, which
// no load takes.
const controlledChannel = "#te\x1b[2Kam"

// refusesTheControlInTheChannel reports err refusing messaging.channel for
// a control character, as a load refuses it.
func refusesTheControlInTheChannel(err error) bool {
	refused := slices.ContainsFunc(config.FieldErrors(err), func(field config.FieldError) bool {
		return field.Key == channelKey
	})

	return refused && errors.Is(err, config.ErrControlCharacter) && errors.Is(err, config.ErrInvalid)
}

func TestSaveEditRefusesTextHoldingATerminalControlAndWritesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	const repo = `{"jira": {"project": "OSS"}}`

	files := layeredOver(t, `{"messaging": {"client_id": "x"}}`, repo)

	read, revision, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("reading the files: %v", err)
	}

	edited := read.Redacted()
	edited.Messaging.Channel = controlledChannel

	// Act
	_, _, err = config.SaveEdit(config.Edit{Files: files, Read: read, Over: revision, Edited: edited})

	// Assert
	written, readErr := os.ReadFile(files.Repo)
	if !refusesTheControlInTheChannel(err) || readErr != nil || string(written) != repo {
		t.Errorf("SaveEdit = %v, and the repository's file holds %q, %v; "+
			"want the channel refused for its control and the file as it was", err, written, readErr)
	}
}

func TestCreateRefusesTextHoldingATerminalControlAndWritesNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	path := filepath.Join(t.TempDir(), config.FileName)
	cfg := config.Default()
	cfg.Messaging.Channel = controlledChannel

	// Act
	err := config.Create(path, cfg)

	// Assert
	_, statErr := os.Lstat(path)
	if !refusesTheControlInTheChannel(err) || !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("Create = %v, and the file is there (%v); want the channel refused and no file", err, statErr)
	}
}

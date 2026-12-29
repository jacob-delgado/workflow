// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

// A credential typed into Settings is kept in the keychain item for an
// address, and so sent there. A repository's file may have come from
// anyone, so where it, or the save into it, would set that address to other
// than the home file's, the save is refused, as `workflow secret set` is.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// baseURLKey is the key that sets the Jira address.
const baseURLKey = "jira.base_url"

// keptSecrets is a fake keychain that counts what it was handed.
type keptSecrets struct{ handed []config.TypedSecret }

// keep keeps every secret typed.
func (k *keptSecrets) keep(typed []config.TypedSecret) error {
	k.handed = append(k.handed, typed...)

	return nil
}

func TestSettingsRefusesACredentialTypedForAnAddressARepositoryChose(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		repo, addressKey string
		typed            func(*config.Config)
	}{
		"a Jira header value": {
			repo: otherAddressRepo, addressKey: baseURLKey,
			typed: func(cfg *config.Config) { cfg.Jira.Headers = map[string]config.Secret{"X-Edge-Auth": typedToken} },
		},
		"a webhook's URL": {
			repo: `{"messaging": {"webhook": "their-hook"}}`, addressKey: config.KeyWebhook,
			typed: func(cfg *config.Config) { cfg.Messaging.WebhookURL = "https://hooks.slack.example/" + typedToken },
		},
		"a forge token where no remote names a host": {
			repo: `{"forge": {"host": "git.elsewhere.example"}}`, addressKey: "forge.host",
			typed: func(cfg *config.Config) { cfg.Forge.Token = typedToken },
		},
		"a Jira token beside an address the save itself would set": {
			repo: projectRepo, addressKey: baseURLKey,
			typed: func(cfg *config.Config) { cfg.Jira.Token, cfg.Jira.BaseURL = typedToken, otherJiraURL },
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			files, read, revision := readLayered(t, testCase.repo)
			edited := read.Redacted()
			testCase.typed(&edited)

			kept := &keptSecrets{}

			// Act
			_, _, err := config.SaveEdit(config.Edit{
				Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
			})

			// Assert
			if !errors.Is(err, config.ErrRepositoryAddress) || !strings.Contains(err.Error(), testCase.addressKey) ||
				strings.Contains(err.Error(), typedToken) || len(kept.handed) != 0 {
				t.Errorf("SaveEdit = %v, the keychain handed %d; want ErrRepositoryAddress naming %s",
					err, len(kept.handed), testCase.addressKey)
			}
		})
	}
}

func TestSettingsKeepsAForgeTokenForTheHostTheRemoteNames(t *testing.T) {
	t.Parallel()

	// Arrange
	const remoteHost = "git.remote.example"

	files, read, revision := readLayered(t, `{"forge": {"host": "git.elsewhere.example"}}`)
	edited := read.Redacted()
	edited.Forge.Token = typedToken
	kept := &keptSecrets{}

	// Act
	_, _, err := config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
		RemoteHost: remoteHost,
	})

	// Assert
	if err != nil || len(kept.handed) != 1 || kept.handed[0].Address != remoteHost {
		t.Errorf("SaveEdit = %v, the keychain handed %+v; want the token kept for the remote's host", err, kept.handed)
	}
}

func TestSettingsRefusesACredentialTypedWhenTheHomeFileCannotBeRead(t *testing.T) {
	t.Parallel()

	// Arrange
	files, read, revision := readLayered(t, projectRepo)
	edited := read.Redacted()
	edited.Jira.Token = typedToken
	kept := &keptSecrets{}

	err := os.WriteFile(files.Home, []byte(`{"jira": `), config.FileMode)
	if err != nil {
		t.Fatalf("breaking the home file: %v", err)
	}

	// Act
	_, _, err = config.SaveEdit(config.Edit{
		Files: files, Read: read, Over: revision, Edited: edited, KeepSecrets: kept.keep,
	})

	// Assert
	if !errors.Is(err, config.ErrInvalid) || len(kept.handed) != 0 {
		t.Errorf("SaveEdit = %v, the keychain handed %d; want the broken home file refused, nothing kept",
			err, len(kept.handed))
	}
}

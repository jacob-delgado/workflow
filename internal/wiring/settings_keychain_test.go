// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

// The terminal's Settings, where a keychain keeps credentials, hands what is
// typed into it to the keychain: a Jira token to the item for its address,
// Slack's secrets to the store that keeps them, so the file holds none.

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/tui"
)

// typedJiraToken and typedForgeToken are tokens typed into Settings.
const (
	typedJiraToken  = "jira-typed-token-4242"
	typedForgeToken = "forge-typed-token-4343"
)

// settingsUnder is a home file holding contents, and the seams of a
// workflow whose keychain is system, reading and saving it, in a directory
// with no remote.
func settingsUnder(t *testing.T, contents string, system keychain.Memo) (string, tui.Deps) {
	t.Helper()

	return settingsOn(t, contents, system, "")
}

// settingsOn is settingsUnder in a repository whose base remote is remote.
func settingsOn(t *testing.T, contents string, system keychain.Memo, remote string) (string, tui.Deps) {
	t.Helper()

	path := writeConfig(t, contents)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}

	deps, _ := keeping(placing(t), system).Deps(t.Context(), cfg, onOrigin(t.TempDir(), remote), nil)

	return path, deps
}

func TestSettingsKeepsATypedJiraTokenInTheKeychainAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	security := &fakeSecurity{}
	path, deps := settingsUnder(t, `{"jira": {"base_url": "`+homeJira+`", "project": "PROJ"}}`, onMacOS(security))
	read, over, _ := deps.Settings.Read()
	read.Jira.Token = config.Secret(typedJiraToken)

	// Act
	_, _, err := deps.Settings.Save(t.Context(), read, nil, over)

	// Assert
	written, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || strings.Contains(string(written), typedJiraToken) ||
		security.held() != typedJiraToken || !strings.Contains(security.line(), `"workflow-jira `+homeJira+`"`) {
		t.Errorf("Save = %v; the file holds %q (%v), the keychain %q in %q; want the token in the item "+
			"for %s alone", err, written, readErr, security.held(), security.line(), homeJira)
	}
}

func TestSettingsKeepsATypedConfluenceTokenInTheItemForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	const wiki = "https://wiki.example.com/confluence"

	security := &fakeSecurity{}
	path, deps := settingsUnder(t, `{"confluence": {"base_url": "`+wiki+`"}}`, onMacOS(security))
	read, over, _ := deps.Settings.Read()
	read.Confluence.Token = config.Secret(typedJiraToken)

	// Act
	_, _, err := deps.Settings.Save(t.Context(), read, nil, over)

	// Assert
	written, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || strings.Contains(string(written), typedJiraToken) ||
		security.held() != typedJiraToken || !strings.Contains(security.line(), `"workflow-confluence `+wiki+`"`) {
		t.Errorf("Save = %v; the file holds %q (%v), the keychain %q in %q; want the token in the item "+
			"for %s alone", err, written, readErr, security.held(), security.line(), wiki)
	}
}

func TestSettingsHandsTypedSlackSecretsToTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	// The keychain will store nothing, so Slack is never asked and the save
	// is refused.
	refusingStores := func(_ context.Context, program proc.Command, _ []byte) ([]byte, error) {
		if program.Args[0] == "-i" {
			return nil, errKeychainLocked
		}

		return []byte(keptPair + "\n"), nil
	}
	before := `{"messaging": {"kind": "slack", "client_id": "` + placedClientID + `", "channel": "#dev"}}`
	path, deps := settingsUnder(t, before, onMacOSRunning(refusingStores))
	read, over, _ := deps.Settings.Read()
	read.Messaging.RefreshToken = typedRefresh

	// Act
	_, _, err := deps.Settings.Save(t.Context(), read, nil, over)

	// Assert
	written, readErr := os.ReadFile(path)
	if !errors.Is(err, slackauth.ErrKeepRefused) || readErr != nil || string(written) != before {
		t.Errorf("Save = %v; the file holds %q (%v); want %v, the file as it was", err, written, readErr,
			slackauth.ErrKeepRefused)
	}
}

func TestSettingsSaveOfWhatItReadKeepsTheTokenSourcesAsTheFileHoldsThem(t *testing.T) {
	t.Parallel()

	// Arrange
	// A keychain keeps the token, so the read shows neither source; the
	// files are read where there is none, as over SSH with no session bus.
	path, deps := settingsUnder(t, `{"jira": {"base_url": "`+homeJira+`", "token_env": "JIRA_TOKEN", `+
		`"token_command": "pass show jira"}}`, onMacOS(&fakeSecurity{}))
	read, over, _ := deps.Settings.Read()

	// Act
	_, _, err := deps.Settings.Save(t.Context(), read, nil, over)

	// Assert
	onDisk, _, readErr := config.LoadLayersAt(config.Files{Home: path})
	if err != nil || readErr != nil || onDisk.Jira.TokenEnv != "JIRA_TOKEN" ||
		onDisk.Jira.TokenCommand != "pass show jira" {
		t.Errorf("Save = %v; the file holds token_env %q, token_command %q (%v); want both as it held them",
			err, onDisk.Jira.TokenEnv, onDisk.Jira.TokenCommand, readErr)
	}
}

func TestASaveInSettingsKeepsTheConfluenceTokenEnvAndCommandAsTheFilesHoldThem(t *testing.T) {
	t.Parallel()

	// Arrange
	path, deps := settingsUnder(t, `{"confluence": {"base_url": "https://wiki.example.com", `+
		`"token_env": "`+wikiVariable+`", "token_command": "pass show wiki"}}`, onMacOS(&fakeSecurity{}))
	read, over, _ := deps.Settings.Read()

	// Act
	_, _, err := deps.Settings.Save(t.Context(), read, nil, over)

	// Assert
	onDisk, _, readErr := config.LoadLayersAt(config.Files{Home: path})
	if err != nil || readErr != nil || onDisk.Confluence.TokenEnv != wikiVariable ||
		onDisk.Confluence.TokenCommand != "pass show wiki" {
		t.Errorf("Save = %v; the file holds token_env %q, token_command %q (%v); want both as it held them",
			err, onDisk.Confluence.TokenEnv, onDisk.Confluence.TokenCommand, readErr)
	}
}

func TestSettingsKeepsATypedForgeTokenForTheRemotesHost(t *testing.T) {
	t.Parallel()

	// Arrange
	security := &fakeSecurity{}
	path, deps := settingsOn(t, `{"jira": {"project": "PROJ"}}`, onMacOS(security), "git@github.com:acme/widgets.git")
	read, over, _ := deps.Settings.Read()
	read.Forge.Token = config.Secret(typedForgeToken)

	// Act
	_, _, err := deps.Settings.Save(t.Context(), read, nil, over)

	// Assert
	written, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || strings.Contains(string(written), typedForgeToken) ||
		security.held() != typedForgeToken || !strings.Contains(security.line(), `"workflow-forge github.com"`) {
		t.Errorf("Save = %v; the file holds %q (%v), the keychain %q in %q; want the token in the item "+
			"for github.com alone", err, written, readErr, security.held(), security.line())
	}
}

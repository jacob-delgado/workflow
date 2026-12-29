// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Where a keychain keeps credentials, the guided config init keeps the
// webhook's URL in the keychain item named for the service it posts to, and
// the file names it: messaging.webhook, never its URL.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
)

// typedWebhook is the webhook URL the guided setup is answered with.
const typedWebhook = "https://hooks.slack.com/services/T0/B0/typedwebhook1234"

func TestConfigInitKeepsTheWebhookInTheKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	security := newSecurity()
	prompt := cmdkit.Prompt{
		Line:   clitest.AnswersThenEnds("", ""),
		Secret: clitest.AnswersThenEnds(typedWebhook),
	}

	// Act
	printed, err := runOnMacOS(t, dir, security, prompt, "config", "init")

	// Assert
	if err != nil || security.keptIn("workflow-webhook slack") != typedWebhook {
		t.Fatalf("config init = %v (%+v), the keychain keeps %q for slack; want the webhook kept there",
			err, printed, security.keptIn("workflow-webhook slack"))
	}

	written, err := os.ReadFile(filepath.Join(dir, config.FileName))
	if err != nil || strings.Contains(string(written), typedWebhook) ||
		!strings.Contains(string(written), `"webhook": "slack"`) {
		t.Errorf("the file holds %s (%v); want the webhook named, no URL", written, err)
	}

	if strings.Contains(printed.Stdout+printed.Stderr, typedWebhook) {
		t.Errorf("the output holds the webhook's URL:\n%+v", printed)
	}
}

func TestConfigInitWithoutAKeychainKeepsTheWebhookInTheFile(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	prompt := cmdkit.Prompt{
		Line:   clitest.AnswersThenEnds("", ""),
		Secret: clitest.AnswersThenEnds(typedWebhook),
	}

	// Act
	_, err := clitest.RunStreams(t, dir, prompt, "config", "init")

	// Assert
	written, readErr := os.ReadFile(filepath.Join(dir, config.FileName))
	if err != nil || readErr != nil || !strings.Contains(string(written), typedWebhook) {
		t.Errorf("config init = %v, the file holds %s (%v); want the webhook's URL in it", err, written, readErr)
	}
}

func TestConfigInitWhoseKeychainRefusesTheWebhookLeavesNoFile(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	security := newSecurity()
	security.refusal = errNotUsrBinSecurity
	prompt := cmdkit.Prompt{
		Line:   clitest.AnswersThenEnds("", ""),
		Secret: clitest.AnswersThenEnds(typedWebhook),
	}

	// Act
	_, err := runOnMacOS(t, dir, security, prompt, "config", "init")

	// Assert
	if err == nil {
		t.Error("config init kept no webhook and said nothing of it")
	}

	noConfigWritten(t, dir)
}

// Without a keychain, a webhook's URL is kept in a file, and over a home file
// only the home file may hold one: a repository's file holding it is refused
// by every later command.
func TestConfigInitOverAHomeFileWithoutAKeychainWritesNoWebhookAndLeavesAConfigurationThatLoads(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.Scripted([]string{"", ""}, []string{typedWebhook}),
		"config", "init")

	// Assert
	written, readErr := os.ReadFile(filepath.Join(where.Dir, config.FileName))
	if err != nil || readErr != nil || strings.Contains(string(written), typedWebhook) ||
		!strings.Contains(printed.Stderr, filepath.Join(where.Home, config.FileName)) {
		t.Fatalf("config init = %v, said:\n%s\nwrote %s (%v); "+
			"want no webhook's URL written, and the home file named for it", err, printed.Stderr, written, readErr)
	}

	_, err = clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")
	if err != nil {
		t.Errorf("config show after config init = %v; want the configuration init wrote to load", err)
	}
}

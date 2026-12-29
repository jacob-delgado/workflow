// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// The guided config init asks for Confluence after Jira, checks its token
// against Confluence, and keeps it as Jira's is kept.

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
)

// guidedConfluenceToken is the Confluence token these tests type.
const guidedConfluenceToken = "confluence-token-for-tests"

// recording is prompt keeping each question it is asked, in order, in
// asked.
func recording(prompt cmdkit.Prompt, asked *[]string) cmdkit.Prompt {
	keep := func(answer func(string) (string, error)) func(string) (string, error) {
		return func(question string) (string, error) {
			*asked = append(*asked, question)

			return answer(question)
		}
	}

	return cmdkit.Prompt{Line: keep(prompt.Line), Secret: keep(prompt.Secret)}
}

func TestConfigInitAsksForConfluenceAfterJira(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	wiki := clitest.WorkingConfluence(t)

	var asked []string

	prompt := recording(clitest.Scripted(
		[]string{clitest.WorkingJira(t), wiki}, []string{guidedToken, guidedConfluenceToken, ""},
	), &asked)

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	// Assert
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	order := strings.Join(asked, "\n")
	jira, wikiAt := strings.Index(order, "Jira personal access token"), strings.Index(order, "Confluence base URL")

	if jira < 0 || wikiAt < jira || !strings.Contains(order, "Confluence personal access token") {
		t.Errorf("config init asked:\n%s\nwant Confluence's address and token after Jira's", order)
	}

	cfg, err := config.Load(t.TempDir(), clitest.Home(t))
	if err != nil || cfg.Confluence.BaseURL != wiki || cfg.Confluence.Token != guidedConfluenceToken {
		t.Errorf("wrote confluence %+v (%v), want the checked address and token kept", cfg.Confluence, err)
	}
}

func TestConfigInitSaysWhomTheConfluenceTokenSignsInAsAndNeverShowsIt(t *testing.T) {
	t.Parallel()

	// Arrange
	prompt := clitest.Scripted(
		[]string{"", clitest.WorkingConfluence(t)}, []string{guidedConfluenceToken, ""},
	)

	// Act
	output, err := clitest.RunGuided(t, t.TempDir(), prompt, "config", "init")

	// Assert
	if err != nil || !strings.Contains(output, "authenticates as Ana Example (ana)") ||
		strings.Contains(output, guidedConfluenceToken) {
		t.Errorf("config init = %v:\n%s\nwant whom the token signs in as said, and the token never", err, output)
	}
}

func TestConfigInitLeavesOutAConfluenceThatFailsItsCheckWhenDeclined(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	refusing := clitest.ConfluenceServer(t, http.StatusUnauthorized).URL

	var asked []string

	prompt := recording(clitest.Scripted([]string{"", refusing, "n"}, []string{guidedConfluenceToken, ""}), &asked)

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	// Assert
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	cfg, err := config.Load(t.TempDir(), clitest.Home(t))
	if err != nil || cfg.Confluence.Configured() ||
		!strings.Contains(strings.Join(asked, "\n"), "The Confluence check did not pass") {
		t.Errorf("wrote confluence %+v (%v), asked %q; want it left out once its check failed and was declined",
			cfg.Confluence, err, asked)
	}
}

func TestConfigInitStopsOnAConfluenceAddressThatIsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	prompt := clitest.Scripted([]string{"", "https://ana:sekret@wiki.example.com"}, []string{guidedConfluenceToken})

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")

	// Assert
	if err == nil || strings.Contains(output, "sekret") {
		t.Errorf("config init = %v:\n%s\nwant it stopped, the login unquoted", err, output)
	}

	noConfigWritten(t, dir)
}

func TestConfigInitKeepsTheConfluenceTokenInTheKeychainForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	wiki := clitest.WorkingConfluence(t)
	security := newSecurity()
	prompt := clitest.Scripted([]string{"", wiki}, []string{guidedConfluenceToken, ""})

	// Act
	printed, err := runOnMacOS(t, dir, security, prompt, "config", "init")
	// Assert
	if err != nil {
		t.Fatalf("config init: %v (%+v)", err, printed)
	}

	item := "workflow-confluence " + wiki
	cfg, _, loadErr := config.LoadLayersAt(config.Files{Home: filepath.Join(clitest.Home(t), config.FileName)})

	if security.keptIn(item) != guidedConfluenceToken || loadErr != nil || cfg.Confluence.Token != "" ||
		!strings.Contains(printed.Stderr, item) {
		t.Errorf("keychain kept %q under %q, file's confluence %+v (%v), stderr %q; want the token in the "+
			"keychain alone, and the item named", security.keptIn(item), item, cfg.Confluence, loadErr,
			printed.Stderr)
	}
}

func TestConfigInitLeavesNoFileWhenTheKeychainCannotKeepTheConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	prompt := clitest.Scripted([]string{"", clitest.WorkingConfluence(t)}, []string{guidedConfluenceToken, ""})

	// Act
	_, err := runOnMacOS(t, dir, refusingSecurity(), prompt, "config", "init")

	// Assert
	if !errors.Is(err, errPromptBroke) {
		t.Errorf("config init = %v, want the keychain's failure surfaced", err)
	}

	noConfigWritten(t, dir)
}

func TestConfigInitKeepsNothingInTheKeychainForAnEmptyConfluenceToken(t *testing.T) {
	t.Parallel()

	// Arrange
	// The Confluence check fails for the empty token, which is saved anyway.
	refusing := clitest.ConfluenceServer(t, http.StatusUnauthorized).URL
	security := newSecurity()
	prompt := clitest.Scripted([]string{"", refusing, "y"}, []string{"", ""})

	// Act
	_, err := runOnMacOS(t, t.TempDir(), security, prompt, "config", "init")

	// Assert
	if err != nil || security.holds() != 0 {
		t.Errorf("config init = %v, keychain holds %d; want nothing kept with no token to keep", err,
			security.holds())
	}
}

func TestConfigInitWithNoTerminalForTheConfluenceTokenSaysToUseTheTemplate(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	prompt := clitest.Scripted([]string{"", clitest.WorkingConfluence(t)}, nil)

	// Act
	_, err := clitest.RunGuided(t, dir, prompt, "config", "init")

	// Assert
	if !errors.Is(err, cmdkit.ErrNoTerminal) {
		t.Errorf("config init = %v, want ErrNoTerminal once the token cannot be read", err)
	}

	noConfigWritten(t, dir)
}

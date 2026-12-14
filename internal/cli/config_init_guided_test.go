// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/keychain"
)

// errPromptBroke is a prompt that cannot read, such as a closed input.
var errPromptBroke = errors.New("prompt failed")

// guidedToken is the Jira token these guided-init tests type at the prompt.
const guidedToken = "jira-token-for-tests"

func TestGuidedInitWritesWhatChecksOut(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	jiraURL := clitest.WorkingJira(t)
	prompt := clitest.Scripted(
		[]string{jiraURL},
		[]string{guidedToken, "https://hooks.slack.example/x"},
	)

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	// Assert
	cfg, err := config.Load(dir, t.TempDir())
	if err != nil {
		t.Fatalf("loading what was written: %v", err)
	}

	if cfg.Jira.BaseURL != jiraURL || cfg.Jira.Token != guidedToken || cfg.Messaging.WebhookURL == "" {
		t.Errorf("wrote jira %+v, messaging %+v, want the checked values kept", cfg.Jira, cfg.Messaging)
	}
}

func TestGuidedInitSkipsAServiceThatFailsItsCheckWhenDeclined(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	badJira := clitest.JiraServer(t, http.StatusUnauthorized, "<html>login</html>", new(atomic.Bool)).URL
	prompt := clitest.Scripted([]string{badJira, "n"}, []string{"bad-token", ""})

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	// Assert
	cfg, err := config.Load(dir, t.TempDir())
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	if cfg.Jira.BaseURL != "" {
		t.Errorf("jira was saved though its check failed and was declined: %+v", cfg.Jira)
	}
}

func TestGuidedInitKeepsAFailedServiceWhenInsisted(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	badJira := clitest.JiraServer(t, http.StatusUnauthorized, "<html>login</html>", new(atomic.Bool)).URL
	prompt := clitest.Scripted([]string{badJira, "y"}, []string{"insisted-token", ""})

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	// Assert
	cfg, err := config.Load(dir, t.TempDir())
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	if cfg.Jira.BaseURL != badJira {
		t.Errorf("jira was not saved though the user insisted: %+v", cfg.Jira)
	}
}

func TestGuidedInitNeverKeepsAnAddressThatIsNotOne(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	prompt := clitest.Scripted([]string{"https://fred:hunter2@jira.example.com", "y"}, []string{"insisted-token"})

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")

	// Assert
	_, statErr := os.Stat(filepath.Join(dir, config.FileName))
	if !errors.Is(err, config.ErrCredentialInBaseURL) || !errors.Is(statErr, os.ErrNotExist) ||
		strings.Contains(output, "anyway") {
		t.Errorf("config init = %v (%s), file %v; want the address refused without asking, nothing written",
			err, output, statErr)
	}
}

func TestGuidedInitWarnsWhenTheFileIsNotGitIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.GitInit(t, dir)

	prompt := clitest.Scripted([]string{""}, []string{""})

	// Act
	printed, err := clitest.RunStreams(t, dir, prompt, "config", "init")
	if err != nil {
		t.Fatalf("config init: %v (%+v)", err, printed)
	}

	// Assert
	// A warning is said about the file written, not part of anything a script
	// would capture, so it is on stderr alone.
	if !strings.Contains(printed.Stderr, "WARN .workflow.json is not ignored by git") ||
		strings.Contains(printed.Stdout, "not ignored") {
		t.Errorf("expected a git-ignore warning on stderr alone:\nstdout:\n%s\nstderr:\n%s",
			printed.Stdout, printed.Stderr)
	}
}

func TestConfigInitTemplateWarnsWhenTheFileIsNotGitIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.GitInit(t, dir)

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, "not ignored by git") {
		t.Errorf("config init --template = %v, said:\n%s\nwant a git-ignore warning on stderr", err, printed.Stderr)
	}
}

func TestGuidedInitStoresTheTokenInTheKeychainWhenChosen(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: t.TempDir()}
	jiraURL := clitest.WorkingJira(t)

	var stored atomic.Value

	prompt := clitest.Scripted([]string{jiraURL, "y"}, []string{guidedToken, ""})
	prompt.StoreSecret = func(_ context.Context, service keychain.Service, secret string) error {
		stored.Store(string(service) + " holds " + secret)

		return nil
	}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, prompt, "config", "init", "--global")
	if err != nil {
		t.Fatalf("config init --global: %v (%+v)", err, printed)
	}

	// Assert
	cfg, err := config.Load(t.TempDir(), where.Home)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	if cfg.Jira.Token != "" || !cfg.Jira.Keychain || stored.Load() != "workflow-jira "+jiraURL+" holds "+guidedToken {
		t.Errorf("token not moved to the keychain item for its address: token kept %t, keychain %t, stored %v",
			cfg.Jira.Token != "", cfg.Jira.Keychain, stored.Load())
	}

	if strings.Contains(printed.Stderr, guidedToken) || !strings.Contains(printed.Stderr, "workflow-jira "+jiraURL) {
		t.Errorf("config init said:\n%s\nwant the keychain item named and the token never shown", printed.Stderr)
	}
}

func TestGuidedInitKeepsARepositoryFilesTokenInTheKeychainForItsAddress(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	jiraURL := clitest.WorkingJira(t)

	var stored atomic.Value

	prompt := clitest.Scripted([]string{jiraURL, "y"}, []string{guidedToken, ""})
	prompt.StoreSecret = func(_ context.Context, service keychain.Service, secret string) error {
		stored.Store(string(service) + " holds " + secret)

		return nil
	}

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")

	// Assert
	cfg, loadErr := config.Load(dir, t.TempDir())
	if err != nil || loadErr != nil || cfg.Jira.Token != "" || !cfg.Jira.Keychain ||
		stored.Load() != "workflow-jira "+jiraURL+" holds "+guidedToken {
		t.Errorf("config init = %v (%s), loaded keychain %t with a token %t (%v), stored %v; want the token in "+
			"the keychain item for its address, the file reading it from there",
			err, output, cfg.Jira.Keychain, cfg.Jira.Token != "", loadErr, stored.Load())
	}
}

func TestGuidedInitKeepsTheTokenInTheFileWhenKeychainDeclined(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	jiraURL := clitest.WorkingJira(t)

	prompt := clitest.Scripted([]string{jiraURL, "n"}, []string{guidedToken, ""})
	prompt.StoreSecret = func(context.Context, keychain.Service, string) error {
		t.Error("stored the token though the offer was declined")

		return errPromptBroke
	}

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	// Assert
	cfg, err := config.Load(dir, t.TempDir())
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	if cfg.Jira.Token != guidedToken || cfg.Jira.Keychain {
		t.Errorf("token not kept in the file: token=%q keychain=%t", cfg.Jira.Token, cfg.Jira.Keychain)
	}
}

func TestGuidedInitReportsAKeychainFailure(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	jiraURL := clitest.WorkingJira(t)

	prompt := clitest.Scripted([]string{jiraURL, "y"}, []string{guidedToken, ""})
	prompt.StoreSecret = func(context.Context, keychain.Service, string) error { return errPromptBroke }

	// Act
	_, err := clitest.RunGuided(t, dir, prompt, "config", "init", "--global")

	// Assert
	if !errors.Is(err, errPromptBroke) {
		t.Errorf("config init returned %v, want the keychain failure surfaced", err)
	}
}

func TestGuidedInitReportsAPromptThatCannotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	broken := cmdkit.Prompt{
		Line:   func(string) (string, error) { return "", errPromptBroke },
		Secret: func(string) (string, error) { return "", errPromptBroke },
	}

	// Act
	_, err := clitest.RunGuided(t, t.TempDir(), broken, "config", "init")

	// Assert
	if !errors.Is(err, errPromptBroke) {
		t.Errorf("config init returned %v, want the prompt failure surfaced", err)
	}
}

func TestGuidedInitReportsAFailureReadingTheToken(t *testing.T) {
	t.Parallel()

	// Arrange
	// The URL reads, but reading the secret token fails.
	broken := cmdkit.Prompt{
		Line:   func(string) (string, error) { return "https://jira.example.com", nil },
		Secret: func(string) (string, error) { return "", errPromptBroke },
	}

	// Act
	_, err := clitest.RunGuided(t, t.TempDir(), broken, "config", "init")

	// Assert
	if !errors.Is(err, errPromptBroke) {
		t.Errorf("config init returned %v, want the token-read failure surfaced", err)
	}
}

func TestConfigInitTemplateWritesGloballyToHome(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.Place{Dir: t.TempDir(), Home: t.TempDir()}

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "init", "--template", "--global")
	if err != nil {
		t.Fatalf("config init --template --global: %v (%+v)", err, printed)
	}

	// Assert
	_, err = os.Stat(filepath.Join(where.Home, config.FileName))
	if err != nil {
		t.Errorf("--global did not write to the home directory: %v", err)
	}
}

func TestGuidedInitStaysQuietWhenTheFileIsGitIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.GitInit(t, dir)

	err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(config.FileName+"\n"), 0o644)
	if err != nil {
		t.Fatalf("writing .gitignore: %v", err)
	}

	prompt := clitest.Scripted([]string{""}, []string{""})

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")
	if err != nil {
		t.Fatalf("config init: %v (%s)", err, output)
	}

	// Assert
	if strings.Contains(output, "not ignored by git") {
		t.Errorf("warned about a file that is ignored:\n%s", output)
	}
}

func TestConfigInitDryRunWritesNoTemplate(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "config", "init", "--template", "--dry-run")
	if err != nil {
		t.Fatalf("config init --template --dry-run: %v (%+v)", err, printed)
	}

	// Assert
	_, statErr := os.Stat(filepath.Join(dir, config.FileName))
	if !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a dry run left a file behind: %v", statErr)
	}

	shown, decodeErr := config.Parse(strings.NewReader(printed.Stdout))
	if decodeErr != nil || shown.Jira.BaseURL != config.Template().Jira.BaseURL {
		t.Errorf("a dry run did not print the template it would write: %v\n%s", decodeErr, printed.Stdout)
	}

	if !strings.Contains(printed.Stderr, "dry run: would write") {
		t.Errorf("a dry run did not say what it would write:\n%s", printed.Stderr)
	}
}

func TestGuidedInitDryRunWritesAndStoresNothing(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	jiraURL := clitest.WorkingJira(t)

	var stored atomic.Bool

	prompt := clitest.Scripted([]string{jiraURL, "y"}, []string{guidedToken, "https://hooks.slack.example/x"})
	prompt.StoreSecret = func(context.Context, keychain.Service, string) error {
		stored.Store(true)

		return nil
	}

	// Act
	printed, err := clitest.RunStreams(t, dir, prompt, "config", "init", "--dry-run")
	if err != nil {
		t.Fatalf("config init --dry-run: %v (%+v)", err, printed)
	}

	// Assert
	_, statErr := os.Stat(filepath.Join(dir, config.FileName))
	if !errors.Is(statErr, os.ErrNotExist) || stored.Load() {
		t.Errorf("a dry run wrote the file (%v) or stored the token in the keychain (%v)", statErr, stored.Load())
	}

	// What it would have written is shown, with the credential masked.
	shown, decodeErr := config.Parse(strings.NewReader(printed.Stdout))
	if decodeErr != nil || shown.Jira.BaseURL != jiraURL || strings.Contains(printed.Stdout, guidedToken) {
		t.Errorf("a dry run did not print the masked file it would write: %v\n%s", decodeErr, printed.Stdout)
	}
}

func TestConfigInitDryRunRefusesAnExistingFile(t *testing.T) {
	t.Parallel()

	// A dry run previews what would happen, and what would happen is a refusal.
	cases := [][]string{
		strings.Fields("config init --template --dry-run"),
		strings.Fields("config init --dry-run"),
	}

	for _, args := range cases {
		name := strings.Join(args, " ")
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			dir := t.TempDir()
			existing := `{"jira":{"base_url":"https://jira.example.com"}}`
			path := clitest.WriteFile(t, dir, existing)

			// Act
			// No prompt: the guided flow refuses before it asks anything.
			printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), args...)

			// Assert
			wantExit(t, err, 4)

			if err == nil || !strings.Contains(err.Error(), "already exists") || printed.Stdout != "" {
				t.Errorf("%s over a file = %v, want it refused with no preview:\n%s", name, err, printed.Stdout)
			}

			kept, readErr := os.ReadFile(path)
			if readErr != nil || string(kept) != existing {
				t.Errorf("%s changed the file: %q (%v)", name, kept, readErr)
			}
		})
	}
}

func TestGuidedInitWithNoWebhookPointsToTheSlackLogin(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	prompt := clitest.Scripted([]string{clitest.WorkingJira(t)}, []string{guidedToken, ""})

	// Act
	output, err := clitest.RunGuided(t, dir, prompt, "config", "init")

	// Assert
	if err != nil || !strings.Contains(output, "workflow slack login") {
		t.Errorf("config init = %v, want it to name workflow slack login for a user token:\n%s", err, output)
	}
}

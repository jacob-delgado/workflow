// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
)

func TestConfigInitTemplateOverAHomeFileWritesAnEmptyLayer(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	written, readErr := os.ReadFile(filepath.Join(where.Dir, config.FileName))
	if err != nil || readErr != nil || strings.TrimSpace(string(written)) != "{}" {
		t.Fatalf("config init = %v; wrote %q (%v); want an empty layer", err, written, readErr)
	}

	if !strings.Contains(printed.Stderr, filepath.Join(where.Home, config.FileName)) {
		t.Errorf("config init said:\n%s\nwant it to name the home file the layer lies over", printed.Stderr)
	}
}

func TestGuidedInitOverAHomeFileKeepsWhatWasLeftBlank(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)

	// Act
	_, err := clitest.RunStreamsAt(t, where, clitest.Scripted([]string{"", ""}, []string{""}), "config", "init")
	// Assert
	if err != nil {
		t.Fatalf("config init: %v", err)
	}

	cfg, err := config.Load(where.Dir, where.Home)
	if err != nil || cfg.Jira.Token != "jira-token-home-1234" || cfg.Messaging.WebhookURL == "" {
		t.Errorf("loaded %+v, %v; want the home file's Jira and webhook kept", cfg, err)
	}
}

func TestConfigShowNamesEveryFileInEffect(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)
	clitest.WriteFile(t, where.Dir, `{"jira": {"project": "OSS"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "show")

	// Assert
	home, repo := filepath.Join(where.Home, config.FileName), filepath.Join(where.Dir, config.FileName)
	if err != nil || !strings.Contains(printed.Stderr, home) || !strings.Contains(printed.Stderr, repo) {
		t.Errorf("config show = %v, said:\n%s\nwant it to name %s and %s", err, printed.Stderr, repo, home)
	}
}

func TestConfigInitForceOverAHomeFileReplacesTheRepositoryLayer(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, command string
		prompt        func(t *testing.T) cmdkit.Prompt
	}{
		{
			name:    "template",
			command: "config init --template --force",
			prompt:  clitest.UnusedPrompt,
		},
		{
			name:    "guided",
			command: "config init --force",
			prompt:  func(*testing.T) cmdkit.Prompt { return clitest.Scripted([]string{"", ""}, []string{""}) },
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			where := clitest.HomeAndRepository(t)
			clitest.WriteFile(t, where.Dir, `{"jira": {"project": "OSS"}}`)

			// Act
			_, err := clitest.RunStreamsAt(t, where, testCase.prompt(t), strings.Fields(testCase.command)...)

			// Assert
			cfg, loadErr := config.Load(where.Dir, where.Home)
			if err != nil || loadErr != nil || cfg.Jira.Project != "" || cfg.Jira.Token != "jira-token-home-1234" {
				t.Errorf("config init = %v; loaded project %q, %v; want the layer replaced over the home file",
					err, cfg.Jira.Project, loadErr)
			}
		})
	}
}

func TestConfigInitTemplateOverAHomeFileWarnsWhenTheLayerIsNotGitIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)
	clitest.GitInit(t, where.Dir)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, "not ignored by git") {
		t.Errorf("config init --template = %v, said:\n%s\nwant a git-ignore warning for the layer", err, printed.Stderr)
	}
}

// A directory laid out as a bare repository, with no repository around it,
// as an archive unpacks, names a program for git to run when it reads the
// index, as asking whether the file written there is ignored does.
func TestConfigInitTemplateRunsNoProgramADirectoryLaidOutAsABareRepositoryNames(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	ran := filepath.Join(t.TempDir(), "fsmonitor-ran")
	clitest.Git(t, dir, "init", "--quiet", "--bare", ".")
	clitest.Git(t, dir, "config", "core.bare", "false")
	clitest.Git(t, dir, "config", "core.worktree", dir)
	clitest.Git(t, dir, "config", "core.fsmonitor", "touch '"+ran+"'; false")

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "config", "init", "--template")

	// Assert
	_, statErr := os.Stat(ran)
	if err != nil || statErr == nil {
		t.Errorf("config init --template = %v, said:\n%s\nwant the file written and the bare repository's "+
			"fsmonitor never run (ran: %t)", err, printed.Stderr, statErr == nil)
	}
}

func TestConfigInitOverAHomeFileThatDoesNotParseSaysSoAndWritesNothing(t *testing.T) {
	t.Parallel()

	cases := map[string][]string{
		"the template":     strings.Fields("config init --template"),
		"the guided setup": strings.Fields("config init"),
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			// The repository's file would lie over the home file, which cannot
			// be read for what it would lie over.
			where := clitest.HomeAndRepository(t)
			clitest.WriteFile(t, where.Home, `{`)

			// Act
			_, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), args...)

			// Assert
			home := filepath.Join(where.Home, config.FileName)
			if err == nil || !strings.Contains(err.Error(), home) {
				t.Errorf("config init over an unreadable home file = %v, want it to name %s", err, home)
			}

			noConfigWritten(t, where.Dir)
		})
	}
}

func TestConfigInitOverAHomeFileIntoADirectoryItCannotWriteSaysSo(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		args   []string
		prompt func(t *testing.T) cmdkit.Prompt
	}{
		"the template": {args: strings.Fields("config init --template"), prompt: clitest.UnusedPrompt},
		"the guided setup, every prompt skipped": {
			args:   strings.Fields("config init"),
			prompt: func(*testing.T) cmdkit.Prompt { return clitest.Scripted([]string{"", ""}, []string{""}) },
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			if os.Geteuid() == 0 {
				t.Skip("root writes into a directory whatever its mode, so the save would succeed")
			}

			where := clitest.HomeAndRepository(t)

			err := os.Chmod(where.Dir, 0o500)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = os.Chmod(where.Dir, 0o700) })

			// Act
			_, err = clitest.RunStreamsAt(t, where, tt.prompt(t), tt.args...)

			// Assert
			if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), config.FileName) {
				t.Errorf("config init into a sealed directory = %v, want the file it could not write named", err)
			}

			noConfigWritten(t, where.Dir)
		})
	}
}

func TestGuidedInitForceOverAHomeFileRemovedWhileItAsksCopiesNoHomeCredential(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)
	clitest.WriteFile(t, where.Dir, `{"jira": {"project": "OSS"}}`)

	home := filepath.Join(where.Home, config.FileName)
	prompt := clitest.Scripted(nil, []string{""})
	// Each question removes the home file, once there to remove.
	prompt.Line = func(string) (string, error) {
		_ = os.Remove(home)

		return "", nil
	}

	// Act
	_, err := clitest.RunStreamsAt(t, where, prompt, "config", "init", "--force")

	// Assert
	written, readErr := os.ReadFile(filepath.Join(where.Dir, config.FileName))
	if !errors.Is(err, config.ErrChangedOnDisk) || readErr != nil || strings.Contains(string(written), "home") {
		t.Errorf("config init --force = %v, and the repository's file holds %q (%v); want it refused, "+
			"with none of the home file's settings copied into it", err, written, readErr)
	}
}

func TestGuidedInitForceRefusesAHomeFileMadeWhileItAsks(t *testing.T) {
	t.Parallel()

	// Arrange
	where := clitest.HomeAndRepository(t)
	repository := clitest.WriteFile(t, where.Dir, `{"jira": {"project": "OSS"}}`)

	home := filepath.Join(where.Home, config.FileName)

	made, err := os.ReadFile(home)
	if err != nil {
		t.Fatalf("reading the home file: %v", err)
	}

	err = os.Remove(home)
	if err != nil {
		t.Fatalf("removing the home file: %v", err)
	}

	prompt := clitest.Scripted(nil, []string{""})
	prompt.Line = func(string) (string, error) { return "", os.WriteFile(home, made, config.FileMode) }

	// Act
	_, err = clitest.RunStreamsAt(t, where, prompt, "config", "init", "--force")

	// Assert
	written, readErr := os.ReadFile(repository)
	if !errors.Is(err, config.ErrChangedOnDisk) || readErr != nil || string(written) != `{"jira": {"project": "OSS"}}` {
		t.Errorf("config init --force = %v, and the repository's file holds %q (%v); want it refused, "+
			"leaving the file as it was over the home file made since", err, written, readErr)
	}
}

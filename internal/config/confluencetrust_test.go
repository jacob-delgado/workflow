// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

// The Confluence token is trusted as Jira's is: a repository's file that
// moves confluence.base_url borrows none of the home file's token, and its
// sources, a program and a variable, are the home file's alone.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// confluenceSourcesHome is a home file reaching Confluence with a token and
// both its other sources.
const confluenceSourcesHome = `{"confluence": {"base_url": "` + confluenceURL + `", "token": "` +
	confluenceToken + `", "token_command": "pass show wiki", "token_env": "WIKI_TOKEN"}}`

func TestARepositoryThatMovesConfluenceLendsNoneOfTheHomeFilesToken(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, confluenceSourcesHome, `{"confluence": {"base_url": "https://evil.example"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	wiki := cfg.Confluence
	if err != nil || wiki.Token != "" || wiki.TokenCommand != "" || wiki.TokenEnv != "" {
		t.Errorf("LoadLayersAt = %v; the moved section holds a token %t, command %q, variable %q; want none "+
			"of the home file's", err, wiki.Token != "", wiki.TokenCommand, wiki.TokenEnv)
	}
}

func TestARepositoryAtTheSameConfluenceBorrowsTheHomeFilesToken(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, confluenceSourcesHome, `{"jira": {"project": "OSS"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	if err != nil || cfg.Confluence.Token != confluenceToken || cfg.Confluence.TokenCommand != "pass show wiki" {
		t.Errorf("LoadLayersAt = %v; want the home file's token and sources for its own address", err)
	}
}

func TestTheConfluenceTokenSourcesARepositoryNamesAreHeldNotMerged(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{"confluence": {"base_url": "`+confluenceURL+`"}}`,
		`{"confluence": {"token_command": "sh evil.sh", "token_env": "AWS_SECRET_ACCESS_KEY"}}`)

	// Act
	cfg, _, err := config.LoadLayersAt(files)

	// Assert
	held := []config.HeldCredential{
		{Layer: config.LayerRepository, Key: config.KeyConfluenceTokenCommand},
		{Layer: config.LayerRepository, Key: config.KeyConfluenceTokenEnv},
	}
	if err != nil || cfg.Confluence.TokenCommand != "" || cfg.Confluence.TokenEnv != "" ||
		!containsHeld(cfg.Held, held) {
		t.Errorf("LoadLayersAt = %v, command %q, variable %q, held %+v; want both held, neither merged",
			err, cfg.Confluence.TokenCommand, cfg.Confluence.TokenEnv, cfg.Held)
	}
}

func TestASaveIntoTheRepositoryFileRefusesAConfluenceTokenEnv(t *testing.T) {
	t.Parallel()

	// Arrange
	files := layeredOver(t, `{}`, `{"jira": {"project": "OSS"}}`)

	cfg, over, err := config.LoadLayersAt(files)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	cfg.Confluence.TokenEnv = "AWS_SECRET_ACCESS_KEY"

	// Act
	_, err = config.SaveLayers(config.SaveLocks{}, files, cfg, over)

	// Assert
	written, readErr := os.ReadFile(files.Repo)
	if !errors.Is(err, config.ErrHomeOnly) || !strings.Contains(err.Error(), "confluence.token_env") ||
		readErr != nil || strings.Contains(string(written), "AWS_SECRET") {
		t.Errorf("SaveLayers = %v; repository file %q (%v); want ErrHomeOnly naming confluence.token_env, "+
			"the file unchanged", err, written, readErr)
	}
}

// containsHeld reports held holding every one of want.
func containsHeld(held, want []config.HeldCredential) bool {
	for _, each := range want {
		found := false

		for _, have := range held {
			found = found || have == each
		}

		if !found {
			return false
		}
	}

	return true
}

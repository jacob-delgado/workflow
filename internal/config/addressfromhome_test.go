// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config_test

// A credential workflow did not keep for an address itself, jira-cli's, goes
// only to the Jira the home file names: a repository's file must never choose
// where one is sent. So a read of the files says whether jira.base_url in
// effect is the home file's.

import (
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

func TestTheJiraAddressIsTheHomeFilesOnlyWhereARepositoryLeavesIt(t *testing.T) {
	t.Parallel()

	homeFile := `{"jira": {"base_url": "` + jiraURL + `"}}`
	sameWithSlash := `{"jira": {"base_url": "` + jiraURL + `/"}}`

	cases := map[string]struct {
		home, repo string
		want       bool
	}{
		"the home file alone":                    {home: homeFile, want: true},
		"a repository's file leaving it":         {home: homeFile, repo: `{"jira": {"project": "PROJ"}}`, want: true},
		"a repository's file setting the same":   {home: homeFile, repo: sameWithSlash, want: true},
		"a repository's file setting another":    {home: homeFile, repo: otherAddressRepo, want: false},
		"a repository's file with no home file":  {repo: otherAddressRepo, want: false},
		"a home file naming no Jira, and a repo": {home: `{}`, repo: otherAddressRepo, want: false},
		"no Jira at all":                         {home: `{}`, want: false},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var files config.Files
			if tt.home != "" {
				files.Home = write(t, t.TempDir(), tt.home)
			}

			if tt.repo != "" {
				files.Repo = write(t, t.TempDir(), tt.repo)
			}

			// Act
			cfg, _, err := config.LoadLayersAt(files)
			// Assert
			if err != nil {
				t.Fatalf("LoadLayersAt: %v", err)
			}

			if cfg.Jira.AddressFromHome != tt.want {
				t.Errorf("AddressFromHome = %t, want %t", cfg.Jira.AddressFromHome, tt.want)
			}
		})
	}
}

func TestAConfigurationNotReadFromTheFilesClaimsNoHomeAddress(t *testing.T) {
	t.Parallel()

	// Act
	cfg := config.Default()

	// Assert
	if cfg.Jira.AddressFromHome {
		t.Error("the defaults claim jira.base_url from the home file")
	}
}

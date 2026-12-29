// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
)

// apiRemote is the remote of the repository these tests run doctor in, whose
// section of the home file is keyed apiKey.
const (
	apiRemote = "https://github.com/acme/api.git"
	apiKey    = "github.com/acme/api"
)

// leftoverIn is a repository on apiRemote holding a .workflow.json of its
// own, which workflow never reads, and that file.
func leftoverIn(t *testing.T) (string, string) {
	t.Helper()

	repo := clitest.RepoWithRemote(t, apiRemote)

	return repo, clitest.WriteFile(t, repo, `{"jira": {"project": "LEFT"}}`)
}

// ignoredFileLine is the line doctor names a leftover file at path in, which
// it never reads.
func ignoredFileLine(path string) string {
	return "Not read:      " + path + " (ignored: only ~/" + config.FileName +
		" is read; move its settings into the repositories section there)"
}

func TestDoctorNamesALeftoverFileAsIgnored(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, leftover := leftoverIn(t)
	clitest.WriteFile(t, clitest.Home(t), `{"jira": {"base_url": "https://jira.example.com", "project": "HOME"}}`)

	// Act
	printed, _ := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if !strings.Contains(printed.Stdout, ignoredFileLine(leftover)+"\n") ||
		strings.Count(printed.Stdout, leftover) != 1 {
		t.Errorf("doctor =\n%s\nwant %s named once as ignored", printed.Stdout, leftover)
	}
}

func TestDoctorNamesALeftoverFileBetweenTheDirectoryAndTheRoot(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.RepoWithRemote(t, apiRemote)
	pkg := filepath.Join(repo, "sub", "pkg")

	err := os.MkdirAll(pkg, 0o750)
	if err != nil {
		t.Fatalf("making %s: %v", pkg, err)
	}

	leftover := clitest.WriteFile(t, filepath.Join(repo, "sub"), `{"jira": {"project": "LEFT"}}`)
	clitest.WriteFile(t, clitest.Home(t), `{}`)

	// Act
	printed, _ := clitest.RunStreams(t, pkg, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if !strings.Contains(printed.Stdout, ignoredFileLine(leftover)+"\n") {
		t.Errorf("doctor in %s =\n%s\nwant %s, in a directory between it and the root, named as ignored",
			pkg, printed.Stdout, leftover)
	}
}

func TestDoctorNamesALeftoverFileWithNoHomeFile(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, leftover := leftoverIn(t)

	// Act
	printed, err := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if !strings.Contains(printed.Stdout, ignoredFileLine(leftover)) ||
		!strings.Contains(printed.Stdout, config.NoConfigHeadline) {
		t.Errorf("doctor = %v,\n%s\nwant %s named as ignored, and no home file found", err, printed.Stdout, leftover)
	}
}

func TestDoctorJSONListsIgnoredFiles(t *testing.T) {
	t.Parallel()

	// Arrange
	repo, leftover := leftoverIn(t)
	clitest.WriteFile(t, clitest.Home(t), `{}`)

	// Act
	printed, _ := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "doctor", "--json")

	// Assert
	var report struct {
		IgnoredFiles []string `json:"ignored_files"`
	}

	err := json.Unmarshal([]byte(printed.Stdout), &report)
	if err != nil || !slices.Equal(report.IgnoredFiles, []string{leftover}) {
		t.Errorf("ignored_files = %q, %v; want [%s]", report.IgnoredFiles, err, leftover)
	}
}

func TestDoctorJSONListsNoIgnoredFileWhereThereIsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.RepoWithRemote(t, apiRemote)
	clitest.WriteFile(t, clitest.Home(t), `{}`)

	// Act
	printed, _ := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "doctor", "--json")

	// Assert
	if !strings.Contains(printed.Stdout, `"ignored_files": []`) {
		t.Errorf("doctor --json =\n%s\nwant an empty ignored_files", printed.Stdout)
	}
}

func TestDoctorNamesTheSectionInEffect(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := clitest.RepoWithRemote(t, apiRemote)
	home := clitest.WriteFile(t, clitest.Home(t), `{"jira": {"project": "HOME"},`+
		` "repositories": {"`+apiKey+`": {"jira": {"project": "API"}}}}`)

	// Act
	printed, _ := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "doctor")
	asJSON, _ := clitest.RunStreams(t, repo, clitest.UnusedPrompt(t), "doctor", "--json")

	// Assert
	if got, want := fieldValue(printed.Stdout, "Configuration"), home+", section "+apiKey; got != want {
		t.Errorf("Configuration: %q, want %q", got, want)
	}

	var report struct {
		Configuration struct {
			Path    string `json:"path"`
			Section string `json:"section"`
		} `json:"configuration"`
	}

	err := json.Unmarshal([]byte(asJSON.Stdout), &report)
	if err != nil || report.Configuration.Path != home || report.Configuration.Section != apiKey {
		t.Errorf("configuration = %+v, %v; want %s and the section %s", report.Configuration, err, home, apiKey)
	}
}

func TestDoctorNamesTheHomeFileAloneOutsideARepository(t *testing.T) {
	t.Parallel()

	// Arrange
	home := clitest.WriteFile(t, clitest.Home(t), `{}`)

	// Act
	printed, _ := clitest.RunStreams(t, t.TempDir(), clitest.UnusedPrompt(t), "doctor")

	// Assert
	if got := fieldValue(printed.Stdout, "Configuration"); got != home {
		t.Errorf("Configuration: %q, want %q, with no section", got, home)
	}
}

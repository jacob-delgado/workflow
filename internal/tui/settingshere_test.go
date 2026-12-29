// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui_test

// Settings' last rows are the home file's section for the repository it was
// opened in, under its key: each empty takes the setting everywhere, which
// its hint names, and what is typed there is saved in that section alone.

import (
	"maps"
	"slices"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/seams"
)

// The section's rows, counted back from the last: the commit scope, the
// forge's issues, the announcement, then the Jira project, first of them.
const (
	sectionAnnounceFromLast = 2
	sectionProjectFromLast  = 6
)

// sectionProject is the Jira project a section of api's sets.
const sectionProject = "API"

// apiSection is the key of the section reposWorld's api repository has.
const apiSection = "github.com/acme/api"

// toSectionRow opens Settings and moves to the section's row back from the
// last.
func toSectionRow(fromLast int) []string {
	return append([]string{reposKey, settingsKey, keyEnd}, slices.Repeat([]string{"k"}, fromLast)...)
}

func TestSettingsShowsTheRepositorySectionUnderItsKey(t *testing.T) {
	t.Parallel()

	// Act
	view := typing(t, reposWorld().live(t, 120, 40), toSectionRow(sectionProjectFromLast)...).View().Content

	// Assert
	requireScreen(t, view, "This repository — "+apiSection, "Jira project here",
		"Left empty, the setting everywhere applies: PROJ.")
}

func TestSavingASectionRowWritesOnlyTheSection(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := reposWorld()

	// Act
	typing(t, repo.live(t, 120, 40),
		append(toSectionRow(sectionProjectFromLast), keyEnter, keyClearLine, pasted(sectionProject), saveKey, saveKey)...)

	// Assert
	section := repo.settings.Repositories[apiSection]
	if section.Jira.Project != sectionProject || repo.settings.Jira.Project != readProject {
		t.Errorf("saved the section's project %q over %q; want API in the section, %s everywhere",
			section.Jira.Project, repo.settings.Jira.Project, readProject)
	}
}

func TestASectionsSwitchOffersAsEverywhereOnAndOff(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := reposWorld()

	// Act
	typing(t, repo.live(t, 120, 40), append(toSectionRow(sectionAnnounceFromLast), keyRight, keyRight, saveKey)...)

	// Assert
	announce := repo.settings.Repositories[apiSection].Messaging.AutoAnnounce
	if announce == nil || *announce {
		t.Errorf("saved the section's announcement %v, want off, two steps on from as everywhere", announce)
	}
}

func TestSettingsShowsNoSectionOutsideARepository(t *testing.T) {
	t.Parallel()

	// Arrange
	outside := reposWorld()
	outside.dirs.here = seams.Place{Dir: oldDir}

	// Act
	view := typing(t, outside.live(t, 120, 40), reposKey, settingsKey, keyEnd).View().Content

	// Assert
	refuseScreen(t, view, "This repository")
}

// withSections is reposWorld with the settings file holding a section for
// api, holding api, and one for web.
func withSections(api config.RepositorySettings) *world {
	repo := reposWorld()
	repo.settings.Repositories = map[config.RepoKey]config.RepositorySettings{
		apiSection:            api,
		"github.com/acme/web": {Messaging: config.RepositoryMessaging{Channel: "#web"}},
	}

	return repo
}

func TestClearingTheSectionsLastRowDropsItAndKeepsTheOthers(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := withSections(config.RepositorySettings{Jira: config.RepositoryJira{Project: sectionProject}})

	// Act
	typing(t, repo.live(t, 120, 40),
		append(toSectionRow(sectionProjectFromLast), keyEnter, keyClearLine, saveKey, saveKey)...)

	// Assert
	_, kept := repo.settings.Repositories[apiSection]
	if kept || repo.settings.Repositories["github.com/acme/web"].Messaging.Channel != "#web" {
		t.Errorf("saved sections %+v; want api's dropped and web's kept", repo.settings.Repositories)
	}
}

func TestASectionsSwitchReadsAsTheSectionSetsIt(t *testing.T) {
	t.Parallel()

	for words, on := range map[string]bool{"On": true, "Off": false} {
		t.Run(words, func(t *testing.T) {
			t.Parallel()

			// Arrange
			repo := withSections(config.RepositorySettings{Messaging: config.RepositoryMessaging{AutoAnnounce: &on}})

			// Act
			view := typing(t, repo.live(t, 120, 40), toSectionRow(sectionAnnounceFromLast)...).View().Content

			// Assert
			requireScreen(t, view, "Announce once CI passes, in this repository "+words)
		})
	}
}

func TestASectionsSwitchTurnedOnIsSavedAsTrue(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := reposWorld()

	// Act
	typing(t, repo.live(t, 120, 40), append(toSectionRow(sectionAnnounceFromLast), keyRight, saveKey)...)

	// Assert
	announce := repo.settings.Repositories[apiSection].Messaging.AutoAnnounce
	if announce == nil || !*announce {
		t.Errorf("saved the section's announcement %v, want on, one step on from as everywhere", announce)
	}
}

// apiSectionAsSpelled is api's section as a home file may spell it, its owner
// and name in another case than the remote's.
const apiSectionAsSpelled = "github.com/Acme/API"

func TestSettingsShowsASectionSpelledInAnotherCase(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := reposWorld()
	repo.settings.Repositories = map[config.RepoKey]config.RepositorySettings{
		apiSectionAsSpelled: {Jira: config.RepositoryJira{Project: sectionProject}},
	}

	// Act
	view := typing(t, repo.live(t, 120, 40), toSectionRow(sectionProjectFromLast)...).View().Content

	// Assert
	requireScreen(t, view, "This repository — "+apiSectionAsSpelled, "Jira project here API")
}

func TestSavingASectionSpelledInAnotherCaseKeepsItsSpelling(t *testing.T) {
	t.Parallel()

	// Arrange
	repo := reposWorld()
	repo.settings.Repositories = map[config.RepoKey]config.RepositorySettings{
		apiSectionAsSpelled: {Jira: config.RepositoryJira{Project: sectionProject}},
	}

	// Act
	typing(t, repo.live(t, 120, 40),
		append(toSectionRow(sectionProjectFromLast), keyEnter, keyClearLine, pasted("NEW"), saveKey, saveKey)...)

	// Assert
	want := map[config.RepoKey]string{apiSectionAsSpelled: "NEW"}

	got := map[config.RepoKey]string{}
	for key, section := range repo.settings.Repositories {
		got[key] = section.Jira.Project
	}

	if !maps.Equal(got, want) {
		t.Errorf("saved the sections' projects %v, want %v: the section edited as the file spells it", got, want)
	}
}

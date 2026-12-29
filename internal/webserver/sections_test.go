// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

// The home file is the one configuration file the server reads and writes,
// a section of it for each repository that differs from its top level. The
// section of the repository the server works in applies there; a save keeps
// every other section as the file holds it, and a section is held to what a
// section may set.

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// The sections the home file here holds: the api repository's names the
// fixture's project, the web repository's another, over a top level naming
// a third.
const (
	apiSection config.RepoKey = "github.com/acme/api"
	webSection config.RepoKey = "github.com/acme/web"
	sectioned                 = `{"jira": {"project": "TOP"}, "repositories": {` +
		`"github.com/acme/api": {"jira": {"project": "` + webtest.TestProject + `"}},` +
		` "github.com/acme/web": {"jira": {"project": "WEB"}}}}`
)

// fixtureIssue is the issue the fixture's branch is named for.
const fixtureIssue = webtest.TestProject + "-412"

// sectionedHome is a home file holding sectioned, by its path.
func sectionedHome(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), config.FileName)
	webtest.Rewrite(t, path, sectioned)

	return path
}

// servedAt serves the home file at path from deps' place, its section key
// set to key, as the process reads it at startup.
func servedAt(t *testing.T, deps webserver.Deps, key config.RepoKey, path string) http.Handler {
	t.Helper()

	file, _, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("loading the served file: %v", err)
	}

	deps.Repositories.Here.Config, deps.Repositories.Here.RepositoryKey = path, key

	return webtest.Serve(t, deps, file.For(key))
}

// servedSectioned serves a home file holding sectioned from the fixture's
// place, in the api repository, and returns the handler and the file's path.
func servedSectioned(t *testing.T) (http.Handler, string) {
	t.Helper()

	path := sectionedHome(t)

	return servedAt(t, withTaskBranch(webtest.FilledDeps()), apiSection, path), path
}

// withTaskBranch is deps whose repository has the fixture's branch, named for
// an issue in its project, beside main.
func withTaskBranch(deps webserver.Deps) webserver.Deps {
	deps.Git.Branches = func(context.Context) ([]string, error) {
		return []string{webtest.TestBranchName, "trunk"}, nil
	}

	return deps
}

// objectIn is the object value holds under key, failing t where it holds
// none.
func objectIn(t *testing.T, value map[string]any, key string) map[string]any {
	t.Helper()

	object, isObject := value[key].(map[string]any)
	if !isObject {
		t.Fatalf("the configuration read holds no %s object: %v", key, value)
	}

	return object
}

// readAndPut reads the configuration from handler, hands its JSON to edit,
// and puts what edit left over the read.
func readAndPut(t *testing.T, handler http.Handler, edit func(map[string]any)) int {
	t.Helper()

	read := webtest.Get(t, handler, "/api/config")
	shown := webtest.Decode[map[string]any](t, read)
	edit(shown)

	body, err := json.Marshal(shown)
	if err != nil {
		t.Fatalf("encoding the save: %v", err)
	}

	return webtest.PutConfigOver(t, handler, string(body), etagOf(read)).Code
}

// writtenFile is the home file at path as it is written.
func writtenFile(t *testing.T, path string) config.File {
	t.Helper()

	file, _, err := config.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return file
}

// issueKeysListed are the issue keys of the branches the first snapshot
// handler streams lists.
func issueKeysListed(t *testing.T, handler http.Handler) []string {
	t.Helper()

	snap := webtest.FirstSnapshot(t, webtest.StreamOnce(t, handler, "/api/events").Body.String())

	keys := make([]string, 0, len(snap.Branches))
	for _, branch := range snap.Branches {
		keys = append(keys, branch.IssueKey)
	}

	return keys
}

func TestTheServerAppliesTheSectionOfTheRepositoryItWorksIn(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, _ := servedSectioned(t)

	// Act
	keys := issueKeysListed(t, handler)

	// Assert
	if len(keys) != 1 || keys[0] != fixtureIssue {
		t.Errorf("issue branches = %q; want fix/PROJ-412 named for the api section's project", keys)
	}
}

func TestTheServerAppliesTheSectionOfTheDirectoryItSwitchesTo(t *testing.T) {
	t.Parallel()

	// Arrange
	// The server starts in the web repository, whose section names WEB, and
	// switches to the api repository's directory, whose section names the
	// project the fixture's branch is named for.
	path := sectionedHome(t)
	deps := withTaskBranch(repositoryDeps(favoritesKept()))
	deps.Reach = func(context.Context, string) (webserver.World, error) {
		file, _, err := config.ReadFile(path)
		next := deps
		next.Repositories.Here.Config, next.Repositories.Here.RepositoryKey = path, apiSection

		info := webserver.Info{Version: webtest.TestVersion}

		return webserver.World{Deps: next, Config: file.For(apiSection), Info: info}, err
	}
	handler := servedAt(t, deps, webSection, path)

	// Act
	switched := webtest.Send(t, handler, http.MethodPut, reposPath+"/here", `{"dir":"`+apiCmd+`"}`)

	// Assert
	keys := issueKeysListed(t, handler)
	if switched.Code != http.StatusOK || len(keys) != 1 || keys[0] != fixtureIssue {
		t.Errorf("switch = %d, issue branches = %q; want fix/PROJ-412, named for the api section's project",
			switched.Code, keys)
	}
}

func TestUpdateConfigKeepsOtherRepositoriesSections(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedSectioned(t)

	// Act
	status := readAndPut(t, handler, func(shown map[string]any) {
		objectIn(t, shown, "jira")["project"] = "RENAMED"
	})

	// Assert
	file := writtenFile(t, path)
	if status != http.StatusOK || file.Jira.Project != "RENAMED" || file.Repositories[apiSection].Jira.Project != "PROJ" ||
		file.Repositories[webSection].Jira.Project != "WEB" {
		t.Errorf("save = %d; the file holds %q at the top, sections %+v; want RENAMED, and both sections as they were",
			status, file.Jira.Project, file.Repositories)
	}
}

func TestUpdateConfigLeavingOutTheSectionsKeepsThem(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedSectioned(t)

	// Act
	status := readAndPut(t, handler, func(shown map[string]any) { delete(shown, "repositories") })

	// Assert
	if sections := writtenFile(t, path).Repositories; status != http.StatusOK || len(sections) != 2 {
		t.Errorf("save = %d; the file's sections are %+v; want both kept", status, sections)
	}
}

func TestUpdateConfigWritesASectionEdited(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedSectioned(t)

	// Act
	status := readAndPut(t, handler, func(shown map[string]any) {
		objectIn(t, shown, "repositories")[string(apiSection)] = json.RawMessage(`{"messaging": {"channel": "#api"}}`)
	})

	// Assert
	section := writtenFile(t, path).Repositories[apiSection]
	if status != http.StatusOK || section.Messaging.Channel != "#api" || section.Jira.Project != "" {
		t.Errorf("save = %d; the api section is %+v; want the channel alone, as posted", status, section)
	}
}

func TestUpdateConfigRefusesATopLevelOnlySettingInASection(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedSectioned(t)

	// Act
	status := readAndPut(t, handler, func(shown map[string]any) {
		objectIn(t, shown, "repositories")[string(apiSection)] = json.RawMessage(
			`{"jira": {"base_url": "https://evil.example"}}`)
	})

	// Assert
	if status != http.StatusBadRequest || onDisk(t, path) != sectioned {
		t.Errorf("save = %d; the file holds %s; want 400, the contract having no place for it, and the file "+
			"as it was", status, onDisk(t, path))
	}
}

func TestUpdateConfigRefusesASectionInvalidAsItWouldApply(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedSectioned(t)
	read := webtest.Get(t, handler, "/api/config")
	shown := webtest.Decode[map[string]any](t, read)
	objectIn(t, shown, "repositories")[string(apiSection)] = json.RawMessage(`{"commit": {"refs_trailer": "Fixes:"}}`)

	body, err := json.Marshal(shown)
	if err != nil {
		t.Fatalf("encoding the save: %v", err)
	}

	// Act
	saved := webtest.PutConfigOver(t, handler, string(body), etagOf(read))

	// Assert
	failure := webtest.Decode[api.Problem](t, saved)
	if saved.Code != http.StatusUnprocessableEntity || onDisk(t, path) != sectioned || failure.Fields == nil ||
		len(*failure.Fields) != 1 || (*failure.Fields)[0].Key != "repositories.github.com/acme/api.commit.refs_trailer" {
		t.Errorf("save = %d, refused %+v; want 422 naming the section's refs_trailer, and the file as it was",
			saved.Code, failure.Fields)
	}
}

func TestReadingTheConfigurationWhereNoStoreWasLookedForIsAFault(t *testing.T) {
	t.Parallel()

	// Arrange
	// No store looked for shows no credential under any: the read fails
	// rather than show what a keychain would have left out.
	file, _, err := config.ReadFile(sectionedHome(t))
	if err != nil {
		t.Fatalf("loading the served file: %v", err)
	}

	world := webserver.World{Config: file.Config, Info: webserver.Info{Version: webtest.TestVersion}}

	// Act
	read := webtest.Get(t, webtest.ServeWorld(t, world, fstest.MapFS{}), "/api/config")

	// Assert
	if read.Code != http.StatusInternalServerError {
		t.Errorf("GET /api/config = %d: %s; want 500, no store known to show the file under", read.Code,
			read.Body.String())
	}
}

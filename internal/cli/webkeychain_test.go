// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Where a keychain keeps credentials, the web server reads the Jira token
// from the keychain item alone, whatever a hand edit puts in the file, and a
// save of what Settings read keeps the edit as the file holds it.

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// servedOnMacOS is the web API workflow --web serves in where, under the
// world's keychain, and the file it reads.
func servedOnMacOS(t *testing.T, where clitest.Place) http.Handler {
	t.Helper()

	ran := rootRun{env: clitest.EnvironmentFor(t, where)}

	_, _, err := executeRootIn(t, ran.env, ran.runInterface, ran.serveWebAt, "--web")
	if err != nil || ran.servers != 1 {
		t.Fatalf("workflow --web = %v, served %d times; want it served once", err, ran.servers)
	}

	return webtest.ServeWorld(t, webserver.World{Deps: ran.deps, Config: ran.cfg, Info: ran.info}, fstest.MapFS{})
}

// heardOnly reports whether every Authorization jira heard carried the
// keychain item's token, and it heard one.
func heardOnly(jira *jiraHearing) bool {
	heard := jira.carried()

	return len(heard) > 0 &&
		!slices.ContainsFunc(heard, func(sent string) bool { return sent != "Bearer "+itemJiraToken })
}

func TestWebConfigReadAfterAHandEditReadsTheItemAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	jira, url := hearingJira(t)
	security := newSecurity()
	security.kept["workflow-jira "+url] = itemJiraToken
	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t), Keychain: onMacOS(security)}
	clitest.WriteFile(t, where.Home, `{"jira": {"base_url": "`+url+`", "project": "PROJ"}}`)
	clitest.SetVariable(t, jiraTokenVariable, variableJiraToken)
	handler := servedOnMacOS(t, where)
	handEdit := `{"jira": {"base_url": "` + url + `", "project": "PROJ", "token": "` + fileJiraToken +
		`", "token_env": "` + jiraTokenVariable + `", "token_command": "echo ` + fileJiraToken + `"}}`
	clitest.WriteFile(t, where.Home, handEdit)

	// Act: read the hand edit, then ask Jira
	read := webtest.Get(t, handler, "/api/config")
	webtest.Get(t, handler, "/api/issues")

	// Assert: the read shows no source of the token, and Jira hears the item's
	if read.Code != http.StatusOK || strings.Contains(read.Body.String(), fileJiraToken) ||
		strings.Contains(read.Body.String(), jiraTokenVariable) || !heardOnly(jira) {
		t.Fatalf("GET /api/config = %d: %s; Jira heard %q; want no source shown, the item's token alone",
			read.Code, read.Body.String(), jira.carried())
	}

	// Act: save what Settings read, then ask Jira again
	saved := webtest.PutConfigOver(t, handler, read.Body.String(), read.Header().Get("ETag"))
	webtest.Get(t, handler, "/api/issues")

	// Assert: the save keeps the edit as the file holds it, and Jira still
	// hears the item's token alone
	written, err := os.ReadFile(filepath.Join(where.Home, config.FileName))
	if saved.Code != http.StatusOK || err != nil || !strings.Contains(string(written), fileJiraToken) ||
		!strings.Contains(string(written), `"token_env": "`+jiraTokenVariable+`"`) || !heardOnly(jira) {
		t.Errorf("PUT /api/config = %d: %s; the file holds %q (%v); Jira heard %q; want the save kept, the "+
			"file's sources as it held them, the item's token alone", saved.Code, saved.Body.String(), written, err,
			jira.carried())
	}
}

func TestWebSettingsKeepsATypedForgeTokenForTheRemotesHost(t *testing.T) {
	t.Parallel()

	// Arrange
	security := newSecurity()
	repo := clitest.RepoWithRemote(t, "git@github.com:acme/widgets.git")
	where := clitest.Place{Dir: repo, Home: clitest.Home(t), Keychain: onMacOS(security)}
	clitest.WriteFile(t, where.Home, `{"jira": {"project": "PROJ"}}`)
	handler := servedOnMacOS(t, where)
	read := webtest.Get(t, handler, "/api/config")
	shown := webtest.Decode[config.Config](t, read)
	shown.Forge.Token = "typed-forge-token-5555"

	// Act
	saved := webtest.PutConfigOver(t, handler, webtest.Marshal(t, shown), read.Header().Get("ETag"))

	// Assert
	if saved.Code != http.StatusOK || security.kept["workflow-forge github.com"] != "typed-forge-token-5555" {
		t.Errorf("PUT /api/config = %d: %s; the keychain keeps %v; want the token in the item for github.com",
			saved.Code, saved.Body.String(), security.kept)
	}
}

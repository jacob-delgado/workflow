// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

// Where a keychain keeps credentials, the Jira token is the keychain item for
// jira.base_url alone: a token in a file, a variable token_env names and a
// command token_command names are never read, and each run warns once of
// each, never of its value. Where there is none, nothing changes.

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// The Jira tokens a world keeps: the keychain's, the file's and the
// variable's, each told apart by Jira.
const (
	itemJiraToken     = "item-jira-token-1111"
	fileJiraToken     = "file-jira-token-2222"
	variableJiraToken = "variable-jira-token-3333"
	jiraTokenVariable = "WF_JIRA_TOKEN"
)

// The warnings a world holding both sources is warned with.
const (
	ignoredFileToken = "jira.token in ~/.workflow.json is ignored"
	ignoredVariable  = "jira.token_env in ~/.workflow.json is ignored"
)

// jiraHearing is a Jira that answers a search with one issue and hears the
// Authorization each request carried.
type jiraHearing struct {
	lock  sync.Mutex
	heard []string
}

// hearingJira is a Jira of the test's own, and its address.
func hearingJira(t *testing.T) (*jiraHearing, string) {
	t.Helper()

	jira := &jiraHearing{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		jira.lock.Lock()
		jira.heard = append(jira.heard, request.Header.Get("Authorization"))
		jira.lock.Unlock()

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(clitest.SearchFixture("PROJ-1")))
	}))
	t.Cleanup(server.Close)

	return jira, server.URL
}

// carried is every Authorization the Jira heard.
func (j *jiraHearing) carried() []string {
	j.lock.Lock()
	defer j.lock.Unlock()

	return slices.Clone(j.heard)
}

// everyJiraSource is a world whose home file holds a Jira token and names a
// variable holding another, set, and whose keychain, when the test hands one,
// keeps a third for the Jira at url.
func everyJiraSource(t *testing.T, url string, security *securityAt) clitest.Place {
	t.Helper()

	where := clitest.Place{Dir: t.TempDir(), Home: clitest.Home(t)}

	if security != nil {
		security.kept["workflow-jira "+url] = itemJiraToken
		where.Keychain = onMacOS(security)
	}

	clitest.WriteFile(t, where.Home, `{"jira": {"base_url": "`+url+`", "token": "`+fileJiraToken+
		`", "token_env": "`+jiraTokenVariable+`"}}`)
	clitest.SetVariable(t, jiraTokenVariable, variableJiraToken)

	return where
}

func TestJiraTokenUnderTheKeychainIsTheItemAlone(t *testing.T) {
	t.Parallel()

	// Arrange
	jira, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "issues")

	// Assert
	if heard := jira.carried(); err != nil || len(heard) == 0 ||
		slices.ContainsFunc(heard, func(sent string) bool { return sent != "Bearer "+itemJiraToken }) {
		t.Fatalf("issues = %v, Jira heard %q; want the keychain item's token alone", err, heard)
	}

	for _, warning := range []string{ignoredFileToken, ignoredVariable} {
		if strings.Count(printed.Stderr, warning) != 1 {
			t.Errorf("stderr said %q; want %q once", printed.Stderr, warning)
		}
	}

	said := printed.Stdout + printed.Stderr
	for _, token := range []string{itemJiraToken, fileJiraToken, variableJiraToken} {
		if strings.Contains(said, token) {
			t.Errorf("the output holds the token %q:\n%s", token, said)
		}
	}
}

func TestJiraTokenWithoutAKeychainIsTheFilesAsBefore(t *testing.T) {
	t.Parallel()

	// Arrange
	jira, url := hearingJira(t)
	where := everyJiraSource(t, url, nil)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "issues")

	// Assert
	if heard := jira.carried(); err != nil || len(heard) == 0 || heard[0] != "Bearer "+fileJiraToken ||
		strings.Contains(printed.Stderr, "ignored") {
		t.Errorf("issues = %v, Jira heard %q, stderr %q; want the file's token, nothing ignored",
			err, heard, printed.Stderr)
	}
}

func TestStatusWarnsOncePerSourceThoughItLoadsTwice(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())
	where.Dir = clitest.GithubRepo(t, "fix/PROJ-1-login")

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "status")
	if err != nil {
		t.Fatalf("status = %v (%+v)", err, printed)
	}

	// Assert
	for _, warning := range []string{ignoredFileToken, ignoredVariable} {
		if strings.Count(printed.Stderr, warning) != 1 {
			t.Errorf("stderr said %q; want %q once", printed.Stderr, warning)
		}
	}
}

func TestStatusOfAnotherDirectoryNeverWarnsOfItsOwnFile(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())
	other := clitest.PRRepo(t, "fix/PROJ-2-logout")
	otherFile := clitest.WriteFile(t, other, `{"jira": {"base_url": "`+url+`", "token": "`+fileJiraToken+`"}}`)

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "status", other)

	// Assert
	if err != nil || strings.Contains(printed.Stderr, otherFile) || strings.Count(printed.Stderr, ignoredFileToken) != 1 {
		t.Errorf("status %s = %v, stderr %q; want %q once, and nothing of %s, which is never read", other, err,
			printed.Stderr, ignoredFileToken, otherFile)
	}
}

func TestQuietKeepsTheIgnoredWarning(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())

	// Act
	printed, err := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "--quiet", "issues")

	// Assert
	if err != nil || !strings.Contains(printed.Stderr, ignoredFileToken) {
		t.Errorf("issues --quiet = %v, stderr %q; want the warning kept", err, printed.Stderr)
	}
}

func TestDoctorSaysNothingOnStderrOfIgnoredSources(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())

	// Act
	printed, _ := clitest.RunStreamsAt(t, where, clitest.UnusedPrompt(t), "doctor")

	// Assert
	if strings.Contains(printed.Stderr, "ignored") {
		t.Errorf("doctor said on stderr %q; want nothing of the ignored sources there", printed.Stderr)
	}
}

func TestTheInterfaceWritesNoWarningToStderr(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())

	// Act
	ran := runRootAt(t, where)

	// Assert
	if ran.err != nil || strings.Contains(ran.stderr, "ignored") {
		t.Errorf("workflow = %v, stderr %q; want the interface opened, nothing said on stderr", ran.err, ran.stderr)
	}
}

func TestConfigFileWithJiraKeychainIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	clitest.WriteFile(t, clitest.Home(t), `{"jira": {"base_url": "https://jira.example.com", "keychain": true}}`)

	// Act
	printed, err := clitest.RunStreams(t, dir, clitest.UnusedPrompt(t), "issues")

	// Assert
	if !strings.Contains(printed.Stderr+errText(err), `"keychain"`) {
		t.Errorf("issues = %v, stderr %q; want the unknown key keychain named", err, printed.Stderr)
	}

	wantExit(t, err, 3)
}

// errText is err's words, or none.
func errText(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

func TestTheWebServerIsHandedTheSourcesTheKeychainIgnores(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())

	// Act
	ran := runRootAt(t, where, "--web")

	// Assert
	want := credentials.Ignored{
		{Where: credentials.WhereHomeFile, What: config.KeyJiraToken},
		{Where: credentials.WhereHomeFile, What: config.KeyJiraTokenEnv},
	}

	if got := ran.deps.Settings.Ignored; ran.err != nil || !slices.Equal(got, want) {
		t.Errorf("workflow --web = %v, handed the server %+v as ignored; want %+v", ran.err, got, want)
	}
}

// ignoringAtHome is a Mac whose keychain keeps credentials, working in a
// directory, under a home file that holds a Jira token, and a directory to
// switch to.
func ignoringAtHome(t *testing.T) (clitest.Place, string) {
	t.Helper()

	start, other := twoDirectories(t)
	home := clitest.Home(t)
	clitest.WriteFile(t, home, `{"jira": {"token": "`+fileJiraToken+`"}}`)

	return clitest.Place{Dir: start, Home: home, Keychain: onMacOS(newSecurity())}, other
}

func TestTheWebServerReachesADirectoryWithTheHomeFilesIgnoredSources(t *testing.T) {
	t.Parallel()

	// Arrange
	where, other := ignoringAtHome(t)
	ran := runRootSwitching(t, where, nil, "--web")

	// Act
	world, err := ran.deps.Reach(t.Context(), other)

	// Assert
	want := credentials.Ignored{{Where: credentials.WhereHomeFile, What: config.KeyJiraToken}}
	if left, reached := ran.deps.Settings.Ignored, world.Deps.Settings.Ignored; err != nil ||
		!slices.Equal(left, want) || !slices.Equal(reached, want) {
		t.Errorf("Reach = %v, ignoring %+v where it left and %+v where it went; want %+v in both",
			err, left, reached, want)
	}
}

func TestTheInterfaceNoticesTheSourcesTheKeychainIgnores(t *testing.T) {
	t.Parallel()

	// Arrange
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())

	// Act
	ran := runRootAt(t, where)

	// Assert
	if view := ansi.Strip(ran.started(t).View().Content); !strings.Contains(view, "Ignoring 2 credentials") {
		t.Errorf("workflow opened an interface showing\n%s\nwant it to notice the 2 sources ignored", view)
	}
}
